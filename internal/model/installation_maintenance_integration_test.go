//go:build integration

package model

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestInstallationMaintenanceFencesPluginEffectsAndInventory(t *testing.T) {
	db := externalOperationDatabase(t)
	require.NoError(t, ApplyInstallationMaintenance(t.Context(), db, InstallationMaintenance{Revision: 1}))
	tx, err := db.BeginTx(t.Context(), nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	require.NoError(t, RequirePluginMaintenanceAdmission(t.Context(), tx, "module.promote"))
	completed := make(chan error, 1)
	go func() {
		completed <- ApplyInstallationMaintenance(t.Context(), db, InstallationMaintenance{Revision: 2, Enabled: true})
	}()
	select {
	case err := <-completed:
		t.Fatalf("barrier passed active effect: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	require.NoError(t, tx.Commit())
	select {
	case err := <-completed:
		require.NoError(t, err)
	case <-time.After(3 * time.Second):
		t.Fatal("barrier did not finish")
	}
	tx, err = db.BeginTx(t.Context(), nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	for _, action := range []string{"external-deployment.admit", "external-deployment.rollback", "module.promote", "module.restore", "pin.override.begin", "observation.try-start", "operation.activate"} {
		require.ErrorIs(t, RequirePluginMaintenanceAdmission(t.Context(), tx, action), ErrInstallationMaintenance, action)
	}
	for _, action := range []string{"external-deployment.read", "external-deployment.withdraw", "pin.override.reconcile", "pin.override.restore", "pin.override.cancel", "observation.get", "observation.request.resolve", "operation.release"} {
		require.NoError(t, RequirePluginMaintenanceAdmission(t.Context(), tx, action), action)
	}
	_, err = LockPluginManager(t.Context(), tx)
	require.ErrorContains(t, err, "paused during maintenance")
	require.NoError(t, tx.Rollback())
	require.NoError(t, ApplyInstallationMaintenance(t.Context(), db, InstallationMaintenance{Revision: 3}))
	require.Error(t, ApplyInstallationMaintenance(t.Context(), db, InstallationMaintenance{Revision: 2, Enabled: true}))
	require.Error(t, ApplyInstallationMaintenance(t.Context(), db, InstallationMaintenance{Revision: 3, Enabled: true}))
	current, err := ReadInstallationMaintenance(t.Context(), db)
	require.NoError(t, err)
	require.False(t, current.Enabled)
}

func TestUnchangedMaintenanceDoesNotQueueBehindActiveEffect(t *testing.T) {
	db := externalOperationDatabase(t)
	state := InstallationMaintenance{Revision: 1}
	require.NoError(t, ApplyInstallationMaintenance(t.Context(), db, state))
	tx, err := db.BeginTx(t.Context(), nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	require.NoError(t, RequirePluginMaintenanceAdmission(t.Context(), tx, "module.promote"))
	result := make(chan error, 1)
	go func() { result <- ApplyInstallationMaintenance(t.Context(), db, state) }()
	select {
	case err := <-result:
		require.NoError(t, err)
	case <-time.After(time.Second):
		t.Fatal("unchanged maintenance blocked on an active reader")
	}
}

func TestMaintenanceRefusesOtherAndUnclassifiedManagerCommands(t *testing.T) {
	db := externalOperationDatabase(t)
	require.NoError(t, ApplyInstallationMaintenance(t.Context(), db, InstallationMaintenance{Revision: 2, Enabled: true}))
	for _, action := range []string{"", "unknown", "plugin_installation.create", "plugin_installation.identity",
		"plugin_installation.enable", "plugin_installation.disable", "plugin_installation.uninstall", "plugin_installation.reinstall",
		"plugin_installation.purge", "plugin_enablement.put", "plugin_enablement.remove", "plugin_entitlement_bundle.import"} {
		t.Run(action, func(t *testing.T) {
			mutated := false
			fingerprint := action + ":sha256:" + strings.Repeat("a", 64)
			if action == "" {
				fingerprint = "plugin_installation.activate:sha256:" + strings.Repeat("a", 64)
			}
			_, err := ExecutePluginManagerCommand(t.Context(), db, PluginManagerCommand{
				Actor: fixtureOperator, IdempotencyKey: "refuse-" + action, Action: action,
				Fingerprint: fingerprint, ExpectedRevision: pluginManagerRevision(t, db), Reason: "Try a paused command",
			}, func(context.Context, Tx) (*PluginManagerChange, error) {
				mutated = true
				return nil, nil
			}, func(context.Context, Tx, int64) (any, error) { return nil, nil })
			requireConflictCode(t, err, "system_maintenance")
			require.False(t, mutated)
		})
	}
	require.Zero(t, pluginManagerRevision(t, db))
	require.Zero(t, pluginManagerAuditCount(t, db))
}

func TestMaintenanceDrainAdmitsContinuationAndLearnsLevel(t *testing.T) {
	db := externalOperationDatabase(t)
	require.NoError(t, ApplyInstallationMaintenance(t.Context(), db, InstallationMaintenance{Revision: 2, Enabled: true}))
	drain := InstallationMaintenance{Revision: 2, Enabled: true, Maintenance: MaintenanceDrain}
	require.NoError(t, ApplyInstallationMaintenance(t.Context(), db, drain))
	current, err := ReadInstallationMaintenance(t.Context(), db)
	require.NoError(t, err)
	require.Equal(t, drain, current)
	require.Error(t, ApplyInstallationMaintenance(t.Context(), db, InstallationMaintenance{Revision: 2, Enabled: true, Maintenance: MaintenancePause}), "same-revision convergence cannot downgrade a learned drain")
	tx, err := db.BeginTx(t.Context(), nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	for _, action := range []string{"external-deployment.admit", "external-deployment.rollback", "module.promote", "module.restore", "module.reserve", "operation.prepare", "operation.activate", "operation.release"} {
		require.NoError(t, RequirePluginMaintenanceAdmission(t.Context(), tx, action), action)
	}
	for _, action := range []string{"observation.try-start", "observation.redeploy", "pin.override.begin", "unknown"} {
		require.ErrorIs(t, RequirePluginMaintenanceAdmission(t.Context(), tx, action), ErrInstallationMaintenance, action)
	}
	require.NoError(t, tx.Rollback())
	require.NoError(t, ApplyInstallationMaintenance(t.Context(), db, InstallationMaintenance{Revision: 3, Maintenance: MaintenanceOff, JobRunnersRetired: true}))
	require.Error(t, ApplyInstallationMaintenance(t.Context(), db, InstallationMaintenance{Revision: 4, Maintenance: MaintenanceOff}), "learning a level must not reverse retirement")
}

func TestMaintenanceDrainRefusesNewGrantButReplaysAndResumes(t *testing.T) {
	db := externalOperationDatabase(t)
	require.NoError(t, ApplyInstallationMaintenance(t.Context(), db, InstallationMaintenance{Revision: 1}))
	prepare := externalGrantFixture(t, db)
	prepared, err := ApplyExternalGrantCommand(t.Context(), db, prepare)
	require.NoError(t, err)
	require.NoError(t, ApplyInstallationMaintenance(t.Context(), db, InstallationMaintenance{Revision: 2, Enabled: true, Maintenance: MaintenanceDrain}))
	replay, err := ApplyExternalGrantCommand(t.Context(), db, prepare)
	require.NoError(t, err)
	require.Equal(t, prepared, replay)
	another := externalGrantFixture(t, db)
	_, err = ApplyExternalGrantCommand(t.Context(), db, another)
	require.ErrorContains(t, err, "maintenance refuses a new operation")
	activate := prepare
	activate.Intent, activate.Action, activate.RequestID = nil, "activate", "start"
	activate.ExpectedRevision = prepared.Revision
	_, err = ApplyExternalGrantCommand(t.Context(), db, activate)
	require.ErrorContains(t, err, "maintenance refuses a new operation")
	require.NoError(t, ApplyInstallationMaintenance(t.Context(), db, InstallationMaintenance{Revision: 3}))
	active, err := ApplyExternalGrantCommand(t.Context(), db, activate)
	require.NoError(t, err)
	require.NoError(t, ApplyInstallationMaintenance(t.Context(), db, InstallationMaintenance{Revision: 4, Enabled: true, Maintenance: MaintenanceDrain}))
	replay, err = ApplyExternalGrantCommand(t.Context(), db, activate)
	require.NoError(t, err)
	require.Equal(t, active, replay)
	suspend := activate
	suspend.Action, suspend.RequestID, suspend.ExpectedRevision = "suspend", "pause", active.Revision
	paused, err := ApplyExternalGrantCommand(t.Context(), db, suspend)
	require.NoError(t, err)
	activate.RequestID, activate.ExpectedRevision = "resume", paused.Revision
	resumed, err := ApplyExternalGrantCommand(t.Context(), db, activate)
	require.NoError(t, err)
	require.Equal(t, grantStateActive, resumed.State)
	release := activate
	release.Action, release.RequestID, release.ExpectedRevision = "release", "release", resumed.Revision
	released, err := ApplyExternalGrantCommand(t.Context(), db, release)
	require.NoError(t, err)
	activate.RequestID, activate.ExpectedRevision = "retry-rollback", released.Revision
	resumed, err = ApplyExternalGrantCommand(t.Context(), db, activate)
	require.NoError(t, err)
	require.Equal(t, grantStateActive, resumed.State)
}

func TestMaintenanceDrainKeepsModuleReceiptReplayAndRequiresGrant(t *testing.T) {
	db := externalOperationDatabase(t)
	require.NoError(t, ApplyInstallationMaintenance(t.Context(), db, InstallationMaintenance{Revision: 1}))
	actor := uuid.New()
	org, targets, _ := externalOperationModules(t, db, actor)
	command := ExternalModuleCommand{OrgID: org, PluginID: "dev.example.workflow", OperationID: uuid.New(), ActorID: actor, RequestID: "reserve", Action: "reserve", Reason: "Freeze accepted work", Targets: targets}
	accepted, err := ApplyExternalModuleOperation(t.Context(), db, command)
	require.NoError(t, err)
	require.NoError(t, ApplyInstallationMaintenance(t.Context(), db, InstallationMaintenance{Revision: 2, Enabled: true, Maintenance: MaintenanceDrain}))
	replay, err := ApplyExternalModuleOperation(t.Context(), db, command)
	require.NoError(t, err)
	require.Equal(t, accepted, replay)
	for _, action := range []string{"reserve", "promote", "restore"} {
		fresh := command
		fresh.RequestID, fresh.Action = "new-"+action, action
		_, err := ApplyExternalModuleOperation(t.Context(), db, fresh)
		require.ErrorContains(t, err, "drain requires an active operation grant", action)
	}
}

func TestMaintenanceLevelMigrationPreservesLegacyEnabledPolicy(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		t.Run(fmt.Sprint(enabled), func(t *testing.T) {
			db := externalOperationDatabase(t)
			up, down := migrationSections(t, 70)
			tx, err := db.BeginTx(t.Context(), nil)
			require.NoError(t, err)
			defer func() { _ = tx.Rollback() }()
			_, err = tx.ExecContext(t.Context(), down)
			require.NoError(t, err)
			_, err = tx.ExecContext(t.Context(), `UPDATE installation_maintenance SET revision=1,enabled=$1`, enabled)
			require.NoError(t, err)
			_, err = tx.ExecContext(t.Context(), up)
			require.NoError(t, err)
			require.NoError(t, tx.Commit())
			state, err := ReadInstallationMaintenance(t.Context(), db)
			require.NoError(t, err)
			want := MaintenanceOff
			if enabled {
				want = MaintenancePause
			}
			require.Equal(t, enabled, state.Enabled)
			require.Equal(t, want, state.Maintenance)
			require.NoError(t, ApplyInstallationMaintenance(t.Context(), db, InstallationMaintenance{Revision: 2, Enabled: true, Maintenance: MaintenanceDrain}))
			require.ErrorContains(t, exerciseSQLMigrationDown(t, db, 70, false), "switch maintenance to pause or off")
			state, err = ReadInstallationMaintenance(t.Context(), db)
			require.NoError(t, err)
			require.Equal(t, MaintenanceDrain, state.Maintenance)
		})
	}
}
