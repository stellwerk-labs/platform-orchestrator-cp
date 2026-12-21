//go:build integration

package model

import (
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestExternalOperationRecoveryReleasesGrantAndReservationsAtomically(t *testing.T) {
	db := externalOperationDatabase(t)
	ctx := t.Context()
	prepare := externalGrantFixture(t, db)
	prepare.Intent.Actions = append(prepare.Intent.Actions, "module.reserve", "module.release", "operation.release")
	grant, err := ApplyExternalGrantCommand(ctx, db, prepare)
	require.NoError(t, err)
	reserve := ExternalModuleCommand{OrgID: grant.OrgID, PluginID: grant.PluginID, OperationID: grant.OperationID,
		ActorID: grant.ActorID, RequestID: "reserve", Action: "reserve", GrantFence: grant.Revision, Reason: "Freeze exact Modules"}
	for _, moduleID := range grant.Intent.Modules {
		reserve.Targets = append(reserve.Targets, ExternalModuleTarget{ModuleUUID: moduleID})
	}
	lease, err := ApplyExternalModuleOperation(ctx, db, reserve)
	require.NoError(t, err)
	activate := prepare
	activate.Intent, activate.Action, activate.RequestID, activate.ExpectedRevision = nil, "activate", "activate", grant.Revision
	grant, err = ApplyExternalGrantCommand(ctx, db, activate)
	require.NoError(t, err)
	target := grant.Intent.Environments[0]
	dispatch := ExternalDispatch{OrgID: grant.OrgID, PluginID: grant.PluginID, OperationID: grant.OperationID,
		ActorID: grant.ActorID, Fence: grant.Revision, Action: "external-deployment.admit", DispatchID: "pending",
		ProjectUUID: target.ProjectID, EnvironmentUUID: target.EnvironmentID, RequestDigest: strings.Repeat("b", 64),
		TargetVersions: grant.Intent.TargetVersions}
	require.NoError(t, RecordExternalDispatch(ctx, db, dispatch))
	recovery := activate
	recovery.ActorID, recovery.Action, recovery.RequestID, recovery.ExpectedRevision = uuid.New(), "recover", "recover", 0
	_, err = ApplyExternalGrantCommand(ctx, db, recovery)
	require.ErrorContains(t, err, "unsettled deployment dispatches")
	unchanged, err := GetExternalOperationGrant(ctx, db, grant.OrgID, grant.PluginID, grant.OperationID)
	require.NoError(t, err)
	require.Equal(t, "active", unchanged.State)
	for _, moduleID := range grant.Intent.Modules {
		reservations, err := db.ListModuleOperationReservations(ctx, nil, grant.OrgID, moduleID, false)
		require.NoError(t, err)
		require.Len(t, reservations, 1)
	}
	require.NoError(t, CompleteExternalDispatch(ctx, db, grant.OrgID, grant.PluginID, grant.OperationID, dispatch.DispatchID,
		ExternalDispatchCompletion{DeploymentID: uuid.New(), Status: "failed", ProjectUUID: target.ProjectID,
			EnvironmentUUID: target.EnvironmentID, RequestDigest: dispatch.RequestDigest}))
	released, err := ApplyExternalGrantCommand(ctx, db, recovery)
	require.NoError(t, err)
	require.Equal(t, "released", released.State)
	require.Equal(t, grant.Revision+1, released.Revision)
	require.Equal(t, &lease.Fence, released.RecoveryModuleFence)
	for _, moduleID := range grant.Intent.Modules {
		reservations, err := db.ListModuleOperationReservations(ctx, nil, grant.OrgID, moduleID, true)
		require.NoError(t, err)
		require.Len(t, reservations, 1)
		require.NotNil(t, reservations[0].ReleasedAt)
		require.Equal(t, &recovery.ActorID, reservations[0].ReleasedBy)
	}
	replay, err := ApplyExternalGrantCommand(ctx, db, recovery)
	require.NoError(t, err)
	require.Equal(t, released, replay)
	activate.ExpectedRevision, activate.RequestID = released.Revision, "late-activate"
	_, err = ApplyExternalGrantCommand(ctx, db, activate)
	require.ErrorContains(t, err, "cannot be reactivated")
}
