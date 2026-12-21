package model

import (
	"context"
	"errors"
)

const (
	MaintenanceOff   = "off"
	MaintenanceDrain = "drain"
	MaintenancePause = "pause"
)

// ResolveMaintenance maps legacy policies to their original meaning. Unknown
// levels pause when enabled, so a newer sender never weakens an older receiver.
func ResolveMaintenance(enabled bool, level string) (string, error) {
	switch level {
	case "":
		if enabled {
			return MaintenancePause, nil
		}
		return MaintenanceOff, nil
	case MaintenanceOff, MaintenanceDrain, MaintenancePause:
		if enabled != (level != MaintenanceOff) {
			return "", errors.New("maintenance level contradicts enabled")
		}
		return level, nil
	default:
		if enabled {
			return MaintenancePause, nil
		}
		return "", errors.New("unknown maintenance level")
	}
}

var ErrInstallationMaintenance = errors.New("installation maintenance pauses new plugin effects")

// InstallationMaintenance mirrors the Data Plane's installation settings.
// The Data Plane advances the revision on every change and stays the
// authority; a Data Plane that predates job Runner retirement reads as false.
type InstallationMaintenance struct {
	Maintenance       string `json:"maintenance"`
	Revision          int64  `json:"revision"`
	Enabled           bool   `json:"enabled"`
	JobRunnersRetired bool   `json:"job_runners_retired"`
}

func ReadInstallationMaintenance(ctx context.Context, db Databaser) (InstallationMaintenance, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return InstallationMaintenance{}, err
	}
	defer func() { _ = tx.Rollback() }()
	var value InstallationMaintenance
	err = tx.QueryRowContext(ctx, `SELECT revision,enabled,job_runners_retired,maintenance FROM installation_maintenance WHERE singleton`).Scan(&value.Revision, &value.Enabled, &value.JobRunnersRetired, &value.Maintenance)
	return value, err
}

// Apply takes the exclusive policy lock. Plugin effect transactions hold its
// shared counterpart until commit, so acknowledgement fences delayed senders.
func ApplyInstallationMaintenance(ctx context.Context, db Databaser, desired InstallationMaintenance) error {
	level, err := ResolveMaintenance(desired.Enabled, desired.Maintenance)
	if err != nil {
		return err
	}
	desired.Maintenance = level
	if desired.Revision < 1 {
		return errors.New("invalid maintenance revision")
	}
	current, err := ReadInstallationMaintenance(ctx, db)
	if err != nil {
		return err
	}
	if current == desired {
		return nil
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	current = InstallationMaintenance{}
	if err = tx.QueryRowContext(ctx, `SELECT revision,enabled,job_runners_retired,maintenance FROM installation_maintenance WHERE singleton FOR UPDATE`).Scan(&current.Revision, &current.Enabled, &current.JobRunnersRetired, &current.Maintenance); err != nil {
		return err
	}
	// Retirement is one-way, so Core may learn it at a revision it holds: an
	// older Core ran while the Data Plane retired job Runners, or schema 69 was
	// rolled back and up again.
	sameRevision := desired.Revision == current.Revision
	learnsRetirement := sameRevision && desired.Enabled == current.Enabled && desired.JobRunnersRetired && !current.JobRunnersRetired && (desired.Maintenance == current.Maintenance || current.Maintenance == MaintenancePause && desired.Maintenance == MaintenanceDrain)
	learnsLevel := sameRevision && desired.Enabled == current.Enabled && desired.JobRunnersRetired == current.JobRunnersRetired && current.Maintenance == MaintenancePause && desired.Maintenance == MaintenanceDrain
	if current.JobRunnersRetired && !desired.JobRunnersRetired {
		return errors.New("job Runner retirement cannot be reversed")
	}
	if desired.Revision < current.Revision || desired.Revision == current.Revision && desired != current && !learnsRetirement && !learnsLevel {
		return errors.New("maintenance revision changed")
	}
	if desired.Revision > current.Revision || learnsRetirement || learnsLevel {
		if _, err = tx.ExecContext(ctx, `UPDATE installation_maintenance SET revision=$1,enabled=$2,job_runners_retired=$3,maintenance=$4 WHERE singleton`, desired.Revision, desired.Enabled, desired.JobRunnersRetired, desired.Maintenance); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func RequirePluginMaintenanceAdmission(ctx context.Context, tx Tx, action string) error {
	var value InstallationMaintenance
	if err := tx.QueryRowContext(ctx, `SELECT revision,enabled,maintenance FROM installation_maintenance WHERE singleton FOR SHARE`).Scan(&value.Revision, &value.Enabled, &value.Maintenance); err != nil {
		return err
	}
	if value.Revision < 1 {
		return ErrInstallationMaintenance
	}
	if !value.Enabled {
		return nil
	}
	if value.Maintenance == MaintenanceDrain {
		switch action {
		case "external-deployment.admit", "external-deployment.rollback", "module.promote", "module.restore", "module.reserve", "operation.prepare", "operation.activate":
			// Grant models verify the existing operation and refuse new roots with a
			// final conflict, after replaying any durable command receipt.
			return nil
		}
	}
	// These actions only observe or settle existing work. Rollback admission,
	// Module restore and Pin begin are deliberately absent.
	switch action {
	case "external-deployment.read", "external-deployment.withdraw", "observation.grant.get", "observation.grant.revoke", "observation.get", "observation.request.get", "observation.redeploy.get", "observation.request.resolve", "observation.run.read", "observation.redeploy.resolve", "operation.suspend", "operation.release", "operation.recover", "module.release", "pin.override.reconcile", "pin.override.restore", "pin.override.cancel", "events.publish":
		return nil
	default:
		return ErrInstallationMaintenance
	}
}
