//go:build integration

package model

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stellwerk-labs/platform-orchestrator-cp/internal/opt"
)

func TestAdoptNativeRunnerRefusesAnEnvironmentWithARunner(t *testing.T) {
	db, _, request := admissionFixture(t)
	env, err := db.GetEnvironmentByUuid(t.Context(), nil, request.OrgID, request.EnvironmentUUID, GetModeDefault)
	require.NoError(t, err)
	tx, err := db.BeginTx(t.Context(), nil)
	require.NoError(t, err)
	_, err = db.CreateRunner(t.Context(), tx, &Runner{OrgId: env.OrgId, Id: "job_pool", RunnerType: "serverless-ecs", RunnerConfiguration: map[string]any{}, StateStorageType: "s3", StateStorageConfiguration: map[string]any{}, CreatedAt: time.Now(), UpdatedAt: time.Now()})
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	env, err = db.UpdateEnvironment(t.Context(), nil, env.OrgId, env.ProjectId, env.Id, &EnvironmentPatch{RunnerId: opt.Of("job_pool"), UpdatedAt: time.Now()})
	require.NoError(t, err)

	tx, err = db.BeginTx(t.Context(), nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	_, conflict := IsErrConflict(AdoptNativeRunner(t.Context(), tx, env, "native_pool"))
	require.True(t, conflict)
	adopted, err := db.GetEnvironmentByUuid(t.Context(), tx, env.OrgId, env.Uuid, GetModeDefault)
	require.NoError(t, err)
	require.Equal(t, "job_pool", adopted.RunnerId.Must())
	require.False(t, adopted.NativeFirstEligible)
}
