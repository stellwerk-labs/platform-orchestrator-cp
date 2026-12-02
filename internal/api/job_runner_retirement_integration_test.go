//go:build integration

package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stellwerk-labs/golib/hecho"
	"github.com/stellwerk-labs/golib/hmessaging"
	"github.com/stellwerk-labs/platform-orchestrator-iam/shared/userid"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"github.com/stellwerk-labs/platform-orchestrator-cp/internal/api/middleware"
	"github.com/stellwerk-labs/platform-orchestrator-cp/internal/model"
)

// After the switch the Data Plane refuses Deployments on job Runners; Core
// refuses to create new ones or to assign one to an Environment without a
// Runner, which the Data Plane asks for on its first deploy.
func TestRetiredJobRunnersCannotBeRegisteredOrAssigned(t *testing.T) {
	f := custodyHandoffFixture(t)
	router := nativeFirstRouter(t, f.db, &hmessaging.RecordingPublisher{})
	register := func(id string, configuration map[string]any) *httptest.ResponseRecorder {
		t.Helper()
		body, err := json.Marshal(map[string]any{"id": id, "runner_configuration": configuration, "state_storage_configuration": map[string]any{"type": "s3", "bucket": "owned-states"}})
		require.NoError(t, err)
		return nativeFirstRequest(router, http.MethodPost, "/orgs/"+f.request.OrgID+"/runners", body)
	}
	job := map[string]any{"type": "kubernetes-agent", "key": nativeAgentTestConfiguration(t)["key"], "job": map[string]any{"namespace": "runner", "service_account": "runner"}}
	nativeFirstRules(t, f.db, f.request.OrgID, model.RunnerRule{RunnerId: f.legacy.Id})
	envs := "/orgs/" + f.request.OrgID + "/projects/project/envs"
	created := decode[Environment](t, nativeFirstRequest(router, http.MethodPost, envs, []byte(`{"id":"runnerless","env_type_id":"development"}`)), http.StatusCreated)
	require.Nil(t, created.RunnerId)
	refresh := envs + "/runnerless/actions/refresh_runner"
	require.Equal(t, http.StatusCreated, register("before_retirement", job).Code)
	require.Equal(t, RefreshRunnerActionResult{RunnerId: f.legacy.Id}, decode[RefreshRunnerActionResult](t, nativeFirstRequest(router, http.MethodPost, refresh+"?dry_run=true", nil), http.StatusOK))

	require.NoError(t, model.ApplyInstallationMaintenance(t.Context(), f.db, model.InstallationMaintenance{Revision: 1, JobRunnersRetired: true}))
	requireErrorCode(t, register("after_retirement", job), http.StatusConflict, model.JobRunnerRetired)
	_, err := f.db.GetRunner(t.Context(), nil, f.request.OrgID, "after_retirement", model.GetModeDefault)
	_, missing := model.IsErrNotFound(err)
	require.True(t, missing)
	require.Equal(t, http.StatusCreated, register("native_after_retirement", nativeAgentTestConfiguration(t)).Code)
	requireErrorCode(t, nativeFirstRequest(router, http.MethodPost, refresh, nil), http.StatusConflict, model.JobRunnerRetired)
	env, err := f.db.GetEnvironment(t.Context(), nil, f.request.OrgID, "project", "runnerless", model.GetModeDefault)
	require.NoError(t, err)
	require.False(t, env.RunnerId.IsSet())
}

// The Data Plane refuses to hand over an Environment whose state head another
// Runner wrote (current_runner_differs), as after an earlier refresh moved a
// deployed job Environment onto the agent without a hand-over. The way out,
// back to the writing job Runner and then the hand-over, stays open after the
// switch.
func TestRetiredJobRunnersLetAnEnvironmentReturnToItsStateWriter(t *testing.T) {
	f := custodyHandoffFixture(t)
	f.settleJobRunnerAdmission(t)
	f.assign(t, f.native, false)
	require.NoError(t, model.ApplyInstallationMaintenance(t.Context(), f.db, model.InstallationMaintenance{Revision: 1, JobRunnersRetired: true}))
	router := nativeFirstRouter(t, f.db, &hmessaging.RecordingPublisher{})
	refresh := func() *httptest.ResponseRecorder {
		return nativeFirstRequest(router, http.MethodPost, "/orgs/"+f.request.OrgID+"/projects/project/envs/development/actions/refresh_runner", nil)
	}
	stranded := refresh()
	require.Equal(t, http.StatusConflict, stranded.Code, stranded.Body.String())
	require.Contains(t, stranded.Body.String(), "is assigned native agent '"+f.native.Id+"' without being Native-first")

	nativeFirstRules(t, f.db, f.request.OrgID, model.RunnerRule{RunnerId: f.legacy.Id})
	moved := refresh()
	require.Equal(t, http.StatusOK, moved.Code, moved.Body.String())
	require.Equal(t, f.legacy.Id, f.state(t).Environment.RunnerId.Must())
	nativeFirstRules(t, f.db, f.request.OrgID, model.RunnerRule{RunnerId: f.native.Id})
	_, err := f.handOver(t.Context(), f.request)
	require.NoError(t, err)
}

// After the switch a job Runner's state configuration only decides whether
// its Environments can be handed over, so it cannot change; the rest of the
// Runner can, and it can be deleted.
func TestRetiredJobRunnerKeepsItsStateConfiguration(t *testing.T) {
	f := custodyHandoffFixture(t)
	spare := nativeFirstExtraRunner(t, f.db, f.request.OrgID, "spare_pool", false)
	router := nativeFirstRouter(t, f.db, &hmessaging.RecordingPublisher{})
	update := func(runner, body string) *httptest.ResponseRecorder {
		return nativeFirstRequest(router, http.MethodPatch, "/orgs/"+f.request.OrgID+"/runners/"+runner, []byte(body))
	}
	moved := `{"state_storage_configuration":{"type":"s3","bucket":"moved-states"}}`
	require.Equal(t, http.StatusOK, update(spare.Id, moved).Code)

	require.NoError(t, model.ApplyInstallationMaintenance(t.Context(), f.db, model.InstallationMaintenance{Revision: 1, JobRunnersRetired: true}))
	requireErrorCode(t, update(f.legacy.Id, moved), http.StatusConflict, model.JobRunnerRetired)
	unchanged := update(f.legacy.Id, `{"description":"Retired","state_storage_configuration":{"type":"s3","bucket":"owned-states"}}`)
	require.Equal(t, http.StatusOK, unchanged.Code, unchanged.Body.String())
	legacy, err := f.db.GetRunner(t.Context(), nil, f.request.OrgID, f.legacy.Id, model.GetModeDefault)
	require.NoError(t, err)
	require.Equal(t, "Retired", legacy.Description.Must())
	require.Equal(t, f.legacy.StateStorageConfiguration, legacy.StateStorageConfiguration)
	deleted := nativeFirstRequest(router, http.MethodDelete, "/orgs/"+f.request.OrgID+"/runners/"+spare.Id, nil)
	require.Equal(t, http.StatusNoContent, deleted.Code, deleted.Body.String())
}

func TestJobRunnerRetirementPreview(t *testing.T) {
	f := custodyHandoffFixture(t)
	nativeFirstCreatedEnvironment(t, f.db, f.native, "native-first")
	nativeFirstRules(t, f.db, f.request.OrgID)
	created := nativeFirstRequest(nativeFirstRouter(t, f.db, &hmessaging.RecordingPublisher{}), http.MethodPost, "/orgs/"+f.request.OrgID+"/projects/project/envs", []byte(`{"id":"runnerless","env_type_id":"development"}`))
	require.Equal(t, http.StatusCreated, created.Code, created.Body.String())
	_, err := f.db.CreateOrg(t.Context(), nil, &model.Org{Id: "beta", CreatedBy: userid.InternalSystemUuid, CreatedAt: time.Now(), Source: model.OrgSourceInternal, Plan: model.OrgPlanCustom})
	require.NoError(t, err)
	beta := nativeFirstExtraRunner(t, f.db, "beta", "beta_pool", false)

	preview, err := model.ReadJobRunnerRetirement(t.Context(), f.db)
	require.NoError(t, err)
	require.Equal(t, &model.JobRunnerRetirement{Organizations: []model.JobRunnerRetirementOrganization{
		{OrgID: f.request.OrgID, JobRunners: []model.RetiringJobRunner{{ID: f.legacy.Id, Type: f.legacy.RunnerType, Environments: 1}},
			Environments: []model.RetiringEnvironment{{ProjectID: "project", EnvID: "development", RunnerID: &f.legacy.Id}, {ProjectID: "project", EnvID: "runnerless"}}},
		{OrgID: "beta", JobRunners: []model.RetiringJobRunner{{ID: beta.Id, Type: beta.RunnerType}}, Environments: []model.RetiringEnvironment{}},
	}}, preview)

	f.exec(t, `INSERT INTO envs(id,org_id,org_uuid,project_id,project_uuid,env_type_id,env_type_uuid,created_at,updated_at,display_name,status,labels)
 SELECT 'bulk-'||g,org_id,org_uuid,project_id,project_uuid,env_type_id,env_type_uuid,created_at,updated_at,display_name,status,labels
 FROM envs CROSS JOIN generate_series(1,1000) g WHERE org_id=$1 AND uuid=$2`)
	preview, err = model.ReadJobRunnerRetirement(t.Context(), f.db)
	require.NoError(t, err)
	require.True(t, preview.Truncated)
	require.Len(t, preview.Organizations[0].Environments, 1000)
}

func TestJobRunnerRetirementPreviewRequiresSettingsRead(t *testing.T) {
	f := custodyHandoffFixture(t)
	reader, other := userid.NewHumanUserId(), userid.NewHumanUserId()
	iam, client := newIAMPeer(t, nil, nil)
	iam.mu.Lock()
	iam.holders["platform_settings_read"] = []uuid.UUID{reader}
	iam.mu.Unlock()
	router, err := hecho.DefaultEchoServerWithValidation(&hecho.ValidatedServerConfig{AppName: "job-runner-retirement", Logger: zap.NewNop(),
		OpenAPIRawSchema: MustDecodeOpenApiSpec(), OpenAPISkipperFn: SkipMaintenanceOpenAPIValidation})
	require.NoError(t, err)
	router.Use(middleware.EchoCtxMiddleware)
	(&Server{Database: f.db, IamClient: client, Logger: zap.NewNop()}).MapRoutes(router)
	read := func(actor uuid.UUID) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodGet, "/platform-settings/job-runners", nil)
		request.Header.Set("From", actor.String())
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		return response
	}
	for _, actor := range []uuid.UUID{other, userid.InternalSystemUuid} {
		require.Equal(t, http.StatusForbidden, read(actor).Code)
	}
	allowed := read(reader)
	require.Equal(t, http.StatusOK, allowed.Code, allowed.Body.String())
	require.Equal(t, "no-store", allowed.Header().Get("Cache-Control"))
	require.JSONEq(t, `{"organizations":[{"org_id":"`+f.request.OrgID+`",
		"job_runners":[{"id":"legacy_pool","type":"kubernetes-agent","environments":1}],
		"environments":[{"project_id":"project","env_id":"development","runner_id":"legacy_pool"}]}],"truncated":false}`, allowed.Body.String())
}
