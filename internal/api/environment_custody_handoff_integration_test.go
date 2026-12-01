//go:build integration

package api

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/require"

	"github.com/stellwerk-labs/platform-orchestrator-cp/internal/model"
	"github.com/stellwerk-labs/platform-orchestrator-cp/internal/opt"
)

// custodyHandoff is a job-Runner Environment with one settled job-Runner
// Deployment whose Runner rules select a Native Runner on the same state
// configuration: the Environment a hand-over is for.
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
	_, err := db.UpdateEnvironment(t.Context(), nil, admission.OrgID, "project", "development", &model.EnvironmentPatch{RunnerId: opt.Of(legacy.Id), UpdatedAt: time.Now()})
	require.NoError(t, err)
	written := admission
	written.NativeTarget = nil
	_, err = model.AuthorizeDeploymentAdmission(t.Context(), db, written)
	require.NoError(t, err)
	_, err = model.SettleDeploymentAdmission(t.Context(), db, written.OrgID, written.AdmissionID, written.ProjectUUID, written.EnvironmentUUID, written.RequestDigest, "succeeded")
	require.NoError(t, err)
	nativeFirstRules(t, db, admission.OrgID, model.RunnerRule{RunnerId: native.Id})
	admission.AdmissionID = uuid.New()
	return custodyHandoff{db: db, native: native, legacy: legacy, admission: admission, request: model.EnvironmentCustodyHandoff{
		OrgID: admission.OrgID, HandoffID: uuid.New(), ProjectUUID: admission.ProjectUUID, EnvironmentUUID: admission.EnvironmentUUID,
		FromRunnerUUID: legacy.Uuid, NativeTarget: *admission.NativeTarget, ActorID: admission.ActorID, Reason: "Retire the job Runner",
	}}
}

// handOver runs the hand-over in a transaction it commits like the API does.
func (f custodyHandoff) handOver(ctx context.Context, request model.EnvironmentCustodyHandoff) (*model.EnvironmentCustodyHandoffResult, error) {
	tx, err := f.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	s := &Server{Database: f.db}
	result, err := model.HandOverEnvironmentCustody(ctx, f.db, tx, request, false, func(ctx context.Context, tx model.Tx, env *model.Environment) (*model.Runner, error) {
		return s.nativeFirstEnvironmentRunner(ctx, tx, env.OrgId, env.ProjectId, env.EnvTypeId)
	})
	if err != nil || result.Replayed {
		return result, err
	}
	return result, tx.Commit()
}

// custodyState is everything a refused hand-over must leave unchanged.
type custodyState struct {
	Epoch       int64
	Environment *model.Environment
	Handoffs    int
}

func (f custodyHandoff) state(t *testing.T, environment uuid.UUID) custodyState {
	t.Helper()
	epoch, err := model.ReadEnvironmentAdmissionEpoch(t.Context(), f.db, nil, f.request.OrgID, environment)
	require.NoError(t, err)
	env, err := f.db.GetEnvironmentByUuid(t.Context(), nil, f.request.OrgID, environment, model.GetModeDefault)
	require.NoError(t, err)
	var handoffs int
	require.NoError(t, f.db.(model.Tx).QueryRowContext(t.Context(), `SELECT count(*) FROM environment_custody_handoffs`).Scan(&handoffs))
	return custodyState{Epoch: epoch, Environment: env, Handoffs: handoffs}
}

func requireHandoffRefused(t *testing.T, err error, code string) {
	t.Helper()
	conflict, ok := model.IsErrConflict(err)
	require.True(t, ok, "%v", err)
	require.Equal(t, code, conflict.Code, conflict.Message)
}

func TestEnvironmentCustodyHandoffRecordsOnceAndReplays(t *testing.T) {
	f := custodyHandoffFixture(t)
	before := f.state(t, f.request.EnvironmentUUID)
	result, err := f.handOver(t.Context(), f.request)
	require.NoError(t, err)
	require.False(t, result.Replayed)
	recorded := result.Handoff
	require.Equal(t, before.Epoch+1, recorded.AdmissionEpoch)
	require.Equal(t, f.legacy.Id, recorded.FromRunnerID)
	after := f.state(t, f.request.EnvironmentUUID)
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
	require.Equal(t, after, f.state(t, f.request.EnvironmentUUID), "a replay changes nothing")

	differentReason, differentIdentity := f.request, f.request
	differentReason.Reason = "Another reason"
	differentIdentity.HandoffID = uuid.New()
	for _, different := range []model.EnvironmentCustodyHandoff{differentReason, differentIdentity} {
		_, err := f.handOver(t.Context(), different)
		requireHandoffRefused(t, err, model.CustodyHandoffDifferent)
		_, err = model.ReplayEnvironmentCustodyHandoff(t.Context(), f.db, different)
		requireHandoffRefused(t, err, model.CustodyHandoffDifferent)
	}
	require.Equal(t, after, f.state(t, f.request.EnvironmentUUID))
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
			_, grant := nativeHistoryGrant(t, f.db, f.admission, nil)
			require.NoError(t, model.RecordExternalDispatch(t.Context(), f.db, model.ExternalDispatch{OrgID: grant.OrgID, PluginID: grant.PluginID, OperationID: grant.OperationID,
				ActorID: f.admission.ActorID, Fence: grant.Revision, Action: "external-deployment.admit", DispatchID: "open", ProjectUUID: f.admission.ProjectUUID,
				EnvironmentUUID: f.admission.EnvironmentUUID, RequestDigest: strings.Repeat("d", 64), TargetVersions: f.admission.ModuleVersions}))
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
			before := f.state(t, f.request.EnvironmentUUID)
			result, err := f.handOver(t.Context(), f.request)
			requireHandoffRefused(t, err, trial.code)
			require.Nil(t, result)
			require.Equal(t, before, f.state(t, f.request.EnvironmentUUID))
		})
	}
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
