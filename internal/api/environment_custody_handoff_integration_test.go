//go:build integration

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pressly/goose/v3"
	"github.com/stellwerk-labs/golib/hecho"
	"github.com/stellwerk-labs/golib/hmessaging"
	iamapi "github.com/stellwerk-labs/platform-orchestrator-iam/shared/genclient"
	"github.com/stellwerk-labs/platform-orchestrator-iam/shared/userid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"github.com/stellwerk-labs/platform-orchestrator-cp/internal/api/middleware"
	"github.com/stellwerk-labs/platform-orchestrator-cp/internal/model"
	"github.com/stellwerk-labs/platform-orchestrator-cp/internal/opt"
	"github.com/stellwerk-labs/platform-orchestrator-cp/internal/ref"
	"github.com/stellwerk-labs/platform-orchestrator-cp/shared/v3/genevents"
)

// custodyHandoff is a job-Runner Environment whose Runner rules select a
// Native Runner on the same state configuration: the Environment a hand-over
// is for.
type custodyHandoff struct {
	db             model.Databaser
	native, legacy *model.Runner
	// request hands the Environment over to native.
	request model.EnvironmentCustodyHandoff
	// admission is a fresh Native admission of the Environment.
	admission model.DeploymentAdmission
}

func custodyHandoffFixture(t *testing.T) custodyHandoff {
	t.Helper()
	db, native, admission := nativeTargetAdmissionFixture(t)
	legacy := nativeFirstExtraRunner(t, db, admission.OrgID, "legacy_pool", false)
	nativeFirstRules(t, db, admission.OrgID, model.RunnerRule{RunnerId: native.Id})
	f := custodyHandoff{db: db, native: native, legacy: legacy, admission: admission, request: model.EnvironmentCustodyHandoff{
		OrgID: admission.OrgID, HandoffID: uuid.New(), ProjectUUID: admission.ProjectUUID, EnvironmentUUID: admission.EnvironmentUUID,
		FromRunnerUUID: legacy.Uuid, NativeTarget: *admission.NativeTarget, ActorID: admission.ActorID, Reason: "Retire the job Runner",
	}}
	f.assign(t, legacy, false)
	return f
}

// assign sets the Environment's Runner and eligibility directly, without a
// hand-over record.
func (f custodyHandoff) assign(t *testing.T, runner *model.Runner, eligible bool) {
	t.Helper()
	f.exec(t, `UPDATE envs SET runner_id=$3,native_first_eligible=$4 WHERE org_id=$1 AND uuid=$2`, runner.Id, eligible)
}

// exec runs statement with the organization and Environment as $1 and $2.
func (f custodyHandoff) exec(t *testing.T, statement string, args ...any) {
	t.Helper()
	_, err := f.db.(model.Tx).ExecContext(t.Context(), statement, append([]any{f.request.OrgID, f.request.EnvironmentUUID}, args...)...)
	require.NoError(t, err)
}

// settleJobRunnerAdmission records a Deployment the job Runner completed.
func (f custodyHandoff) settleJobRunnerAdmission(t *testing.T) {
	t.Helper()
	written := f.admission
	written.AdmissionID, written.NativeTarget = uuid.New(), nil
	_, err := model.AuthorizeDeploymentAdmission(t.Context(), f.db, written)
	require.NoError(t, err)
	_, err = model.SettleDeploymentAdmission(t.Context(), f.db, written.OrgID, written.AdmissionID, written.ProjectUUID, written.EnvironmentUUID, written.RequestDigest, "succeeded")
	require.NoError(t, err)
}

// recordPluginDispatch records a plugin Deployment dispatch of the Environment.
func (f custodyHandoff) recordPluginDispatch(t *testing.T) model.ExternalDispatch {
	t.Helper()
	_, grant := nativeHistoryGrant(t, f.db, f.admission, nil)
	dispatch := model.ExternalDispatch{OrgID: grant.OrgID, PluginID: grant.PluginID, OperationID: grant.OperationID, ActorID: f.admission.ActorID, Fence: grant.Revision,
		Action: "external-deployment.admit", DispatchID: "job-runner", ProjectUUID: f.admission.ProjectUUID, EnvironmentUUID: f.admission.EnvironmentUUID,
		RequestDigest: strings.Repeat("d", 64), TargetVersions: f.admission.ModuleVersions}
	require.NoError(t, model.RecordExternalDispatch(t.Context(), f.db, dispatch))
	return dispatch
}

// completePluginDispatch settles dispatch with a Deployment that changed the Environment.
func (f custodyHandoff) completePluginDispatch(t *testing.T, dispatch model.ExternalDispatch) {
	t.Helper()
	completion := model.ExternalDispatchCompletion{DeploymentID: uuid.New(), ProjectUUID: dispatch.ProjectUUID, EnvironmentUUID: dispatch.EnvironmentUUID, RequestDigest: dispatch.RequestDigest, Status: "succeeded"}
	require.NoError(t, model.CompleteExternalDispatch(t.Context(), f.db, dispatch.OrgID, dispatch.PluginID, dispatch.OperationID, dispatch.DispatchID, completion))
}

// handOver runs the hand-over in a transaction it commits like the API does.
func (f custodyHandoff) handOver(ctx context.Context, request model.EnvironmentCustodyHandoff) (*model.EnvironmentCustodyHandoffResult, error) {
	tx, err := f.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	result, err := model.HandOverEnvironmentCustody(ctx, f.db, tx, request, false, (&Server{Database: f.db}).selectNativeFirstRunner)
	if err != nil || result.Replayed {
		return result, err
	}
	return result, tx.Commit()
}

// checkCustody runs the Native-first custody check for runner.
func (f custodyHandoff) checkCustody(t *testing.T, runner *model.Runner) error {
	t.Helper()
	tx, err := f.db.BeginTx(t.Context(), nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	env, err := f.db.GetEnvironmentByUuid(t.Context(), tx, f.request.OrgID, f.request.EnvironmentUUID, model.GetModeForUpdate)
	require.NoError(t, err)
	return model.CheckNativeFirstRunnerAssignment(t.Context(), tx, env, runner)
}

// custodyState is everything a refused hand-over must leave unchanged.
type custodyState struct {
	Epoch       int64
	Environment *model.Environment
	Handoffs    int
}

func (f custodyHandoff) state(t *testing.T) custodyState {
	t.Helper()
	epoch, err := model.ReadEnvironmentAdmissionEpoch(t.Context(), f.db, nil, f.request.OrgID, f.request.EnvironmentUUID)
	require.NoError(t, err)
	env, err := f.db.GetEnvironmentByUuid(t.Context(), nil, f.request.OrgID, f.request.EnvironmentUUID, model.GetModeDefault)
	require.NoError(t, err)
	var handoffs int
	require.NoError(t, f.db.(model.Tx).QueryRowContext(t.Context(), `SELECT count(*) FROM environment_custody_handoffs`).Scan(&handoffs))
	return custodyState{Epoch: epoch, Environment: env, Handoffs: handoffs}
}

func requireConflictCode(t *testing.T, err error, code string) {
	t.Helper()
	conflict, ok := model.IsErrConflict(err)
	require.True(t, ok, "%v", err)
	require.Equal(t, code, conflict.Code, conflict.Message)
}

func TestEnvironmentCustodyHandoffRecordsOnceAndReplays(t *testing.T) {
	f := custodyHandoffFixture(t)
	before := f.state(t)
	result, err := f.handOver(t.Context(), f.request)
	require.NoError(t, err)
	require.False(t, result.Replayed)
	recorded := result.Handoff
	require.Equal(t, before.Epoch+1, recorded.AdmissionEpoch)
	require.Equal(t, f.legacy.Id, recorded.FromRunnerID)
	after := f.state(t)
	require.Equal(t, recorded.AdmissionEpoch, after.Epoch)
	require.Equal(t, before.Handoffs+1, after.Handoffs)
	require.True(t, after.Environment.NativeFirstEligible)
	require.Equal(t, f.native.Id, after.Environment.RunnerId.Must())
	require.Equal(t, after.Environment, result.Environment)

	replayed, err := f.handOver(t.Context(), f.request)
	require.NoError(t, err)
	require.True(t, replayed.Replayed)
	require.Nil(t, replayed.Environment)
	stored, err := model.ReplayEnvironmentCustodyHandoff(t.Context(), f.db, f.request)
	require.NoError(t, err)
	for _, replay := range []model.EnvironmentCustodyHandoff{replayed.Handoff, *stored} {
		require.True(t, recorded.CreatedAt.Equal(replay.CreatedAt))
		replay.CreatedAt = recorded.CreatedAt
		require.Equal(t, recorded, replay)
	}
	require.Equal(t, after, f.state(t), "a replay changes nothing")

	differentReason, differentIdentity := f.request, f.request
	differentReason.Reason = "Another reason"
	differentIdentity.HandoffID = uuid.New()
	for _, different := range []model.EnvironmentCustodyHandoff{differentReason, differentIdentity} {
		_, err := f.handOver(t.Context(), different)
		requireConflictCode(t, err, model.CustodyHandoffDifferent)
		_, err = model.ReplayEnvironmentCustodyHandoff(t.Context(), f.db, different)
		requireConflictCode(t, err, model.CustodyHandoffDifferent)
	}
	require.Equal(t, after, f.state(t))
}

func TestEnvironmentCustodyHandoffRefusesEachPrecondition(t *testing.T) {
	for _, trial := range []struct {
		name, code string
		arrange    func(t *testing.T, f *custodyHandoff)
	}{
		{"inactive Environment", model.CustodyHandoffNotActive, func(t *testing.T, f *custodyHandoff) {
			_, err := f.db.UpdateEnvironment(t.Context(), nil, f.request.OrgID, "project", "development", &model.EnvironmentPatch{Status: opt.Of(model.EnvironmentStatusDeleting), UpdatedAt: time.Now()})
			require.NoError(t, err)
		}},
		{"Native-first Environment", model.CustodyHandoffAlreadyNativeFirst, func(t *testing.T, f *custodyHandoff) {
			f.request.EnvironmentUUID, f.request.FromRunnerUUID = nativeFirstCreatedEnvironment(t, f.db, f.native, "native-first").Uuid, f.native.Uuid
		}},
		{"unsettled admission", model.EnvironmentBusy, func(t *testing.T, f *custodyHandoff) {
			written := f.admission
			written.NativeTarget = nil
			_, err := model.AuthorizeDeploymentAdmission(t.Context(), f.db, written)
			require.NoError(t, err)
		}},
		{"open plugin dispatch", model.CustodyHandoffPluginOperation, func(t *testing.T, f *custodyHandoff) {
			f.recordPluginDispatch(t)
		}},
		{"another current Runner", model.CustodyHandoffRunnerDiffers, func(t *testing.T, f *custodyHandoff) {
			f.request.FromRunnerUUID = f.native.Uuid
		}},
		{"rules select another Native Runner", model.CustodyHandoffRulesDiffer, func(t *testing.T, f *custodyHandoff) {
			other := nativeFirstExtraRunner(t, f.db, f.request.OrgID, "other_native", true)
			nativeFirstRules(t, f.db, f.request.OrgID, model.RunnerRule{RunnerId: other.Id})
		}},
		{"rules select the job Runner", model.CustodyHandoffRulesDiffer, func(t *testing.T, f *custodyHandoff) {
			nativeFirstRules(t, f.db, f.request.OrgID, model.RunnerRule{RunnerId: f.legacy.Id})
		}},
		{"target profile changed", model.CustodyHandoffTargetUnqualified, func(t *testing.T, f *custodyHandoff) {
			f.request.NativeTarget.ToolsDigest = strings.Repeat("c", 64)
		}},
		{"job Runner on another state configuration", model.CustodyHandoffStateDiffers, func(t *testing.T, f *custodyHandoff) {
			state := map[string]any{"type": "s3", "bucket": "job-states"}
			_, err := f.db.UpdateRunner(t.Context(), nil, f.request.OrgID, f.legacy.Id, &model.RunnerPatch{StateStorageConfiguration: &state, UpdatedAt: time.Now()})
			require.NoError(t, err)
		}},
	} {
		t.Run(trial.name, func(t *testing.T) {
			f := custodyHandoffFixture(t)
			trial.arrange(t, &f)
			before := f.state(t)
			result, err := f.handOver(t.Context(), f.request)
			requireConflictCode(t, err, trial.code)
			require.Nil(t, result)
			require.Equal(t, before, f.state(t))
		})
	}
}

func TestEnvironmentCustodyHandoffAcceptsFailedDeletion(t *testing.T) {
	f := custodyHandoffFixture(t)
	_, err := f.db.UpdateEnvironment(t.Context(), nil, f.request.OrgID, "project", "development", &model.EnvironmentPatch{Status: opt.Of(model.EnvironmentStatusDeleteFailed), UpdatedAt: time.Now()})
	require.NoError(t, err)
	_, err = f.handOver(t.Context(), f.request)
	require.NoError(t, err)
	env := f.state(t).Environment
	require.True(t, env.NativeFirstEligible)
	require.Equal(t, f.native.Id, env.RunnerId.Must())
	require.Equal(t, model.EnvironmentStatusDeleteFailed, env.Status, "deleting it again runs through the agent")
}

func TestEnvironmentCustodyHandoffWaitsForTheAdmissionLock(t *testing.T) {
	f := custodyHandoffFixture(t)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	held, err := f.db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = held.Rollback() }()
	var holder int
	require.NoError(t, held.QueryRowContext(ctx, `SELECT pg_backend_pid()`).Scan(&holder))
	epoch, err := model.ReadEnvironmentAdmissionEpoch(ctx, f.db, held, f.request.OrgID, f.request.EnvironmentUUID)
	require.NoError(t, err)
	require.NoError(t, model.CheckEnvironmentAdmissionEpoch(ctx, f.db, held, f.request.OrgID, f.request.EnvironmentUUID, epoch))
	done := make(chan error, 1)
	go func() {
		_, err := f.handOver(ctx, f.request)
		done <- err
	}()
	waitFinalDeletionLock(t, f.db, holder, 0)
	require.NoError(t, held.Commit())
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-ctx.Done():
		t.Fatal("the hand-over did not finish after the admission lock was released")
	}
}

func TestEnvironmentCustodyHandoffMigrationRefusesToDiscardRecords(t *testing.T) {
	f := custodyHandoffFixture(t)
	_, err := f.handOver(t.Context(), f.request)
	require.NoError(t, err)
	var schema string
	require.NoError(t, f.db.(model.Tx).QueryRowContext(t.Context(), `SELECT current_schema()`).Scan(&schema))
	raw := nativeFirstSQLDatabase(t, schema)
	require.ErrorContains(t, goose.DownToContext(t.Context(), raw, "migrations", 65), "cannot discard Environment custody hand-overs")
	stored, err := model.ReplayEnvironmentCustodyHandoff(t.Context(), f.db, f.request)
	require.NoError(t, err)
	require.NotNil(t, stored, "a refused downgrade keeps the record")
}

// Each Native check starts at the hand-over record. Without the record, the
// same Environment made Native-first directly is refused by that check alone.
func TestEnvironmentCustodyHandoffRestartsTheNativeChecks(t *testing.T) {
	const historyAdvanced = "native_admission_history_advanced"
	t.Run("custody", func(t *testing.T) {
		f := custodyHandoffFixture(t)
		f.settleJobRunnerAdmission(t)
		f.assign(t, f.native, true)
		require.ErrorContains(t, f.checkCustody(t, f.native), "custody history cannot be verified")
		f.assign(t, f.legacy, false)
		_, err := f.handOver(t.Context(), f.request)
		require.NoError(t, err)
		require.NoError(t, f.checkCustody(t, f.native))
		sameState := nativeFirstExtraRunner(t, f.db, f.request.OrgID, "other_native", true)
		require.ErrorContains(t, f.checkCustody(t, sameState), "custody changed", "the record anchors one registration")
	})
	t.Run("admission history", func(t *testing.T) {
		f := custodyHandoffFixture(t)
		// Job-Runner Deployments from before admission guards left state but no guard.
		f.exec(t, `UPDATE envs SET provider_state_required=true WHERE org_id=$1 AND uuid=$2`)
		f.assign(t, f.native, true)
		_, err := model.AuthorizeDeploymentAdmission(t.Context(), f.db, f.admission)
		requireConflictCode(t, err, historyAdvanced)
		f.assign(t, f.legacy, false)
		f.settleJobRunnerAdmission(t)
		handoff, err := f.handOver(t.Context(), f.request)
		require.NoError(t, err)
		first := settleNativeAdmission(t, f.db, f.admission, "succeeded")
		require.Equal(t, handoff.Handoff.AdmissionEpoch+1, first.Epoch)
		unaware := f.admission
		unaware.AdmissionID = uuid.New()
		_, err = model.AuthorizeDeploymentAdmission(t.Context(), f.db, unaware)
		requireConflictCode(t, err, historyAdvanced)
	})
	t.Run("plugin history", func(t *testing.T) {
		f := custodyHandoffFixture(t)
		dispatch := f.recordPluginDispatch(t)
		f.completePluginDispatch(t, dispatch)
		// The dispatch's effect also requires known state; clear that so only
		// the plugin history can refuse.
		f.exec(t, `UPDATE envs SET provider_state_required=false WHERE org_id=$1 AND uuid=$2`)
		f.assign(t, f.native, true)
		_, err := model.AuthorizeDeploymentAdmission(t.Context(), f.db, f.admission)
		requireConflictCode(t, err, historyAdvanced)
		f.assign(t, f.legacy, false)
		_, err = f.handOver(t.Context(), f.request)
		require.NoError(t, err)
		first := settleNativeAdmission(t, f.db, f.admission, "succeeded")
		dispatch.DispatchID, dispatch.RequestDigest = "after-handoff", strings.Repeat("e", 64)
		require.NoError(t, model.RecordExternalDispatch(t.Context(), f.db, dispatch))
		f.completePluginDispatch(t, dispatch)
		next := f.admission
		next.AdmissionID, next.NativeAdmissionWatermark = uuid.New(), first
		_, err = model.AuthorizeDeploymentAdmission(t.Context(), f.db, next)
		requireConflictCode(t, err, historyAdvanced)
	})
}

func TestEnvironmentCustodyHandoffAPI(t *testing.T) {
	f := custodyHandoffFixture(t)
	f.settleJobRunnerAdmission(t)
	dataPlane := userid.NewServiceUserTokenId()
	var revoked atomic.Bool
	iam := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/platform-principals/"+dataPlane.String() {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(iamapi.PlatformPrincipal{Id: dataPlane, DisplayName: "Data Plane", Credential: iamapi.PlatformPrincipalCredentialStaticToken,
				GeneratedAt: time.Now(), GeneratedBy: uuid.New()})
			return
		}
		var body iamapi.InternalAuthorizeBody
		if !assert.NoError(t, json.NewDecoder(r.Body).Decode(&body)) {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		assert.Equal(t, f.request.ActorID, body.UserId)
		assert.Equal(t, []iamapi.ResourcePermissionCheck{orgCheck(f.request.OrgID, PermissionRunnerWrite)}, body.Checks)
		if revoked.Load() {
			w.WriteHeader(http.StatusForbidden)
		} else {
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	t.Cleanup(iam.Close)
	client, err := iamapi.NewClientWithResponses(iam.URL)
	require.NoError(t, err)
	publisher := &hmessaging.RecordingPublisher{}
	router, err := hecho.DefaultEchoServerWithValidation(&hecho.ValidatedServerConfig{AppName: "custody-handoff", Logger: zap.NewNop(), OpenAPIRawSchema: MustDecodeOpenApiSpec()})
	require.NoError(t, err)
	router.Use(middleware.EchoCtxMiddleware)
	(&Server{Logger: zap.NewNop(), Database: f.db, IamClient: client, DeploymentAdmissionIdentity: dataPlane, Publisher: publisher}).MapRoutes(router)
	put := func(caller uuid.UUID, body EnvironmentCustodyHandoffRequest) *httptest.ResponseRecorder {
		t.Helper()
		payload, err := json.Marshal(body)
		require.NoError(t, err)
		request := httptest.NewRequest(http.MethodPut, "/orgs/"+f.request.OrgID+"/environment-custody-handoffs/"+f.request.HandoffID.String(), bytes.NewReader(payload))
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("From", caller.String())
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		return response
	}
	body := EnvironmentCustodyHandoffRequest{ProjectUuid: f.request.ProjectUUID, EnvironmentUuid: f.request.EnvironmentUUID, FromRunnerUuid: f.request.FromRunnerUUID,
		NativeTarget: pipelineJSON[NativeExecutionTargetReference](f.request.NativeTarget), ActorId: f.request.ActorID, Reason: f.request.Reason}
	before := f.state(t)

	for _, caller := range []uuid.UUID{f.request.ActorID, userid.InternalSystemUuid} {
		requireErrorCode(t, put(caller, body), http.StatusForbidden, "deployment_admission_service_forbidden")
	}
	system := body
	system.ActorId = userid.InternalSystemUuid
	requireErrorCode(t, put(dataPlane, system), http.StatusForbidden, "plugin_actor_forbidden")
	revoked.Store(true)
	requireErrorCode(t, put(dataPlane, body), http.StatusForbidden, "plugin_actor_forbidden")
	revoked.Store(false)
	nativeFirstRules(t, f.db, f.request.OrgID, model.RunnerRule{RunnerId: f.legacy.Id})
	requireErrorCode(t, put(dataPlane, body), http.StatusConflict, model.CustodyHandoffRulesDiffer)
	nativeFirstRules(t, f.db, f.request.OrgID, model.RunnerRule{RunnerId: f.native.Id})

	dryRun := body
	dryRun.DryRun = ref.Ref(true)
	preview := decode[EnvironmentCustodyHandoff](t, put(dataPlane, dryRun), http.StatusOK)
	require.True(t, preview.DryRun)
	require.False(t, preview.Replayed)
	require.Nil(t, preview.AdmissionEpoch)
	require.Equal(t, f.legacy.Id, preview.FromRunnerId)
	require.Equal(t, before, f.state(t), "a dry run writes nothing")
	require.Empty(t, publisher.Messages())

	recorded := decode[EnvironmentCustodyHandoff](t, put(dataPlane, body), http.StatusCreated)
	require.False(t, recorded.Replayed)
	require.Equal(t, before.Epoch+1, *recorded.AdmissionEpoch)
	require.Equal(t, body.NativeTarget, recorded.NativeTarget)
	after := f.state(t)
	require.True(t, after.Environment.NativeFirstEligible)
	require.Equal(t, f.native.Id, after.Environment.RunnerId.Must())
	messages := publisher.Messages()
	require.Len(t, messages, 1)
	require.Equal(t, string(genevents.IoPlatformOrchestratorEnvironmentUpdated), messages[0].Subject)

	revoked.Store(true)
	replayed := decode[EnvironmentCustodyHandoff](t, put(dataPlane, body), http.StatusOK)
	require.True(t, replayed.Replayed, "confirming a hand-over needs no current actor authority")
	require.True(t, recorded.CreatedAt.Equal(*replayed.CreatedAt))
	recorded.Replayed, recorded.CreatedAt = true, replayed.CreatedAt
	require.Equal(t, recorded, replayed)
	revoked.Store(false)
	different := body
	different.Reason = "Another reason"
	requireErrorCode(t, put(dataPlane, different), http.StatusConflict, model.CustodyHandoffDifferent)
	require.Equal(t, after, f.state(t))
	require.Len(t, publisher.Messages(), 1)
}

// An admission that holds the Environment lock while the hand-over waits for
// it commits first: the hand-over must then see its unsettled guard.
func TestEnvironmentCustodyHandoffSeesAnAdmissionThatCommittedWhileItWaited(t *testing.T) {
	f := custodyHandoffFixture(t)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	// An admission takes the Environment lock, then the organization's provider
	// lifecycle row. Holding that row keeps the admission inside its lock.
	lifecycle, err := f.db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = lifecycle.Rollback() }()
	var holder int
	require.NoError(t, lifecycle.QueryRowContext(ctx, `SELECT pg_backend_pid()`).Scan(&holder))
	_, err = lifecycle.ExecContext(ctx, `INSERT INTO provider_lifecycle_epochs(org_id) VALUES($1) ON CONFLICT DO NOTHING`, f.request.OrgID)
	require.NoError(t, err)
	_, err = lifecycle.ExecContext(ctx, `SELECT epoch FROM provider_lifecycle_epochs WHERE org_id=$1 FOR UPDATE`, f.request.OrgID)
	require.NoError(t, err)
	admitted := make(chan error, 1)
	go func() {
		written := f.admission
		written.NativeTarget = nil
		_, err := model.AuthorizeDeploymentAdmission(ctx, f.db, written)
		admitted <- err
	}()
	admission := waitFinalDeletionLock(t, f.db, holder, 0)
	handedOver := make(chan error, 1)
	go func() {
		_, err := f.handOver(ctx, f.request)
		handedOver <- err
	}()
	waitFinalDeletionLock(t, f.db, admission, admission)
	require.NoError(t, lifecycle.Commit())
	require.NoError(t, <-admitted)
	requireConflictCode(t, <-handedOver, model.EnvironmentBusy)
}
