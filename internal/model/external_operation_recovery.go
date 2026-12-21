package model

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"

	"github.com/google/uuid"
	"github.com/lib/pq"
)

// releaseTerminalOperation runs under the same grant lock as dispatch
// admission. The grant, exact Module reservations and recovery receipt commit
// together, after every dispatch has reached its terminal Core state.
func releaseTerminalOperation(ctx context.Context, db Databaser, tx Tx, grant *ExternalOperationGrant, actor uuid.UUID, reason string) (int64, error) {
	if !slices.Contains(grant.Intent.Actions, "operation.release") || !slices.Contains(grant.Intent.Actions, "module.release") {
		return 0, NewErrConflict("the frozen operation did not delegate both releases")
	}
	var pending bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM external_operation_dispatches
		WHERE org_id=$1 AND plugin_id=$2 AND operation_id=$3 AND state <> 'settled')`,
		grant.OrgID, grant.PluginID, grant.OperationID).Scan(&pending); err != nil {
		return 0, err
	}
	if pending {
		return 0, NewErrConflict("operation still has unsettled deployment dispatches")
	}
	lockIdentity, _ := json.Marshal([]string{grant.OrgID, grant.PluginID, grant.OperationID.String()})
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, string(lockIdentity)); err != nil {
		return 0, err
	}
	var fence int64
	var state string
	var ids pq.StringArray
	err := tx.QueryRowContext(ctx, `SELECT fence,state,module_uuids FROM external_module_operations
		WHERE org_id=$1 AND plugin_id=$2 AND operation_id=$3 FOR UPDATE`, grant.OrgID, grant.PluginID, grant.OperationID).
		Scan(&fence, &state, &ids)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	modules := make([]string, 0, len(grant.Intent.Modules))
	for _, module := range grant.Intent.Modules {
		modules = append(modules, module.String())
	}
	slices.Sort(modules)
	if !slices.Equal(modules, []string(ids)) {
		return 0, NewErrConflict("Module reservation does not match the frozen grant")
	}
	if state == externalStateReleased {
		return fence, nil
	}
	for _, module := range modules {
		moduleID, err := uuid.Parse(module)
		if err != nil {
			return 0, err
		}
		if _, err := db.GetModuleCatalogue(ctx, tx, grant.OrgID, module, GetModeForUpdate); err != nil {
			return 0, err
		}
		reservationOperationID := externalModuleReservationOperationID(grant.OperationID, grant.PluginID, moduleID, fence)
		reservations, err := db.ListModuleOperationReservations(ctx, tx, grant.OrgID, moduleID, true)
		if err != nil {
			return 0, err
		}
		index := slices.IndexFunc(reservations, func(reservation ModuleOperationReservation) bool {
			return reservation.Namespace == grant.PluginID && reservation.OperationID == reservationOperationID && reservation.RelatedResourceID == grant.OperationID.String()
		})
		if index < 0 {
			return 0, NewErrConflict("operation reservation ownership changed")
		}
		reservation := reservations[index]
		if _, err := db.ReleaseModuleOperationReservation(ctx, tx, grant.OrgID, reservation.ID, reservation.ResourceVersion, actor, reason); err != nil {
			return 0, err
		}
	}
	_, err = tx.ExecContext(ctx, `UPDATE external_module_operations SET state='released',updated_at=now()
		WHERE org_id=$1 AND plugin_id=$2 AND operation_id=$3`, grant.OrgID, grant.PluginID, grant.OperationID)
	return fence, err
}
