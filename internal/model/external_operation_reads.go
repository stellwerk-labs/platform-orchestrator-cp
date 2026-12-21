package model

import (
	"context"
	"database/sql"
	"slices"

	"github.com/google/uuid"
	"github.com/lib/pq"
)

// ValidateExternalOperationRead permits inspection after suspension or release,
// but never turns a retained grant into execution authority. Callers must also
// check current installation and IAM permissions for the grant's current actor.
func ValidateExternalOperationRead(grant *ExternalOperationGrant, fence int64, action string, environments []ExternalOperationEnvironment, versions map[uuid.UUID]uuid.UUID) error {
	if grant == nil || fence <= 0 || grant.Revision != fence || grant.ActorID == uuid.Nil {
		return NewErrConflict("inspection requires the current operation grant")
	}
	if action != "external-deployment.readiness" && action != "external-deployment.plan" && action != "external-deployment.read" {
		return NewErrBadRequest("unsupported operation inspection action")
	}
	if !slices.Contains(grant.Intent.Actions, action) {
		return NewErrConflict("inspection action is outside the frozen grant")
	}
	if len(environments) == 0 {
		return NewErrBadRequest("exact inspection scope is required")
	}
	for _, environment := range environments {
		if !slices.Contains(grant.Intent.Environments, environment) {
			return NewErrConflict("inspection environment is outside the frozen grant")
		}
	}
	for module, version := range versions {
		if version == uuid.Nil || grant.Intent.TargetVersions[module.String()] != version {
			return NewErrConflict("inspection target is outside the frozen grant")
		}
	}
	return nil
}

// LookupExternalOperationEnvironments resolves only the UUIDs validated when
// the stored grant was prepared. Deleting rows remain present until Core
// commits their final deletion.
func LookupExternalOperationEnvironments(ctx context.Context, db Databaser, grant ExternalOperationGrant) (map[uuid.UUID]uuid.UUID, error) {
	current := make(map[uuid.UUID]uuid.UUID, len(grant.Intent.Environments))
	if len(grant.Intent.Environments) == 0 {
		return current, nil
	}
	ids := make([]string, 0, len(grant.Intent.Environments))
	for _, target := range grant.Intent.Environments {
		ids = append(ids, target.EnvironmentID.String())
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	rows, err := tx.QueryContext(ctx, `SELECT uuid,project_uuid FROM envs WHERE org_id=$1 AND uuid=ANY($2::uuid[])`, grant.OrgID, pq.Array(ids))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var environment, project uuid.UUID
		if err := rows.Scan(&environment, &project); err != nil {
			return nil, err
		}
		current[environment] = project
	}
	return current, rows.Err()
}
