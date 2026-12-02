//go:build integration

package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stellwerk-labs/platform-orchestrator-cp/internal/model"
)

func TestRetiredJobRunnersCannotBeRegisteredOrAssigned(t *testing.T) {
	f := custodyHandoffFixture(t)
	router := finalDeletionRouter(t, f.db)
	register := func(id string, configuration map[string]any) *httptest.ResponseRecorder {
		t.Helper()
		body, err := json.Marshal(map[string]any{"id": id, "runner_configuration": configuration, "state_storage_configuration": map[string]any{"type": "s3", "bucket": "owned-states"}})
		require.NoError(t, err)
		return nativeFirstRequest(router, http.MethodPost, "/orgs/"+f.request.OrgID+"/runners", body)
	}
	job := map[string]any{"type": "kubernetes-agent", "key": nativeAgentTestConfiguration(t)["key"], "job": map[string]any{"namespace": "runner", "service_account": "runner"}}
	refresh := func() *httptest.ResponseRecorder {
		return nativeFirstRequest(router, http.MethodPost, "/orgs/"+f.request.OrgID+"/projects/project/envs/development/actions/refresh_runner", nil)
	}
	nativeFirstRules(t, f.db, f.request.OrgID, model.RunnerRule{RunnerId: f.legacy.Id})
	require.Equal(t, http.StatusCreated, register("before_retirement", job).Code)
	require.Equal(t, http.StatusOK, refresh().Code)

	require.NoError(t, model.ApplyInstallationMaintenance(t.Context(), f.db, model.InstallationMaintenance{Revision: 1, JobRunnersRetired: true}))
	requireErrorCode(t, register("after_retirement", job), http.StatusConflict, model.JobRunnerRetired)
	_, err := f.db.GetRunner(t.Context(), nil, f.request.OrgID, "after_retirement", model.GetModeDefault)
	_, missing := model.IsErrNotFound(err)
	require.True(t, missing)
	require.Equal(t, http.StatusCreated, register("native_after_retirement", nativeAgentTestConfiguration(t)).Code)
	before := f.state(t)
	requireErrorCode(t, refresh(), http.StatusConflict, model.JobRunnerRetired)
	require.Equal(t, before, f.state(t))
}
