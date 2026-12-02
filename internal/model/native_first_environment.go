package model

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/stellwerk-labs/platform-orchestrator-cp/shared/v3/genclient"
)

// Native assignment, including the adoption that can make an Environment
// without a Runner Native-first, follows the same admission-lock-before-row
// order as a writer. Legacy assignment keeps its existing row-lock boundary.
func GetEnvironmentForRunnerAssignment(ctx context.Context, db Databaser, tx Tx, org, project, id string) (*Environment, error) {
	if tx == nil {
		return nil, NewErrBadRequest("Runner assignment requires a transaction")
	}
	before, err := db.GetEnvironment(ctx, tx, org, project, id, GetModeDefault)
	if err != nil {
		return nil, err
	}
	if before.NativeFirstEligible || !before.RunnerId.IsSet() {
		if err := lockExternalDispatchEnvironment(ctx, tx, before.Uuid); err != nil {
			return nil, err
		}
	}
	current, err := db.GetEnvironment(ctx, tx, org, project, id, GetModeForUpdate)
	if err != nil {
		return nil, err
	}
	if current.Uuid != before.Uuid {
		return nil, NewErrConflict("Environment lifecycle changed during Runner assignment")
	}
	return current, nil
}

// AdoptNativeRunner makes an Environment that never had a Runner Native-first
// on the native agent runner, as if it were created now. The Data Plane
// compiles a Deployment only after the Environment has a Runner, and no
// writer ever removes one, so without a Runner nothing can have run there:
// the provider state is known empty.
func AdoptNativeRunner(ctx context.Context, tx Tx, env *Environment, runner string) error {
	result, err := tx.ExecContext(ctx, `UPDATE envs SET runner_id=$3,native_first_eligible=true,provider_state_required=false,updated_at=$4
 WHERE org_id=$1 AND uuid=$2 AND runner_id IS NULL AND NOT native_first_eligible`, env.OrgId, env.Uuid, runner, time.Now().UTC())
	if err != nil {
		return err
	}
	adopted, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if adopted != 1 {
		return NewErrConflict("the Environment got a Runner before it could adopt its native agent")
	}
	return nil
}

func CheckNativeFirstRunnerAssignment(ctx context.Context, tx Tx, env *Environment, runner *Runner) error {
	if tx == nil || !env.NativeFirstEligible {
		return NewErrBadRequest("Native-first assignment requires a locked eligible Environment")
	}
	if runner.RunnerType != string(genclient.RunnerTypeNativeAgent) {
		return NewErrConflict("Native-first Environment requires a Native Runner")
	}
	anchor, err := nativeCustodyAnchor(ctx, tx, env)
	if err != nil || anchor == nil {
		return err
	}
	kind, digest, err := runner.StateStorageDigest()
	if err != nil || anchor.RunnerUUID != runner.Uuid || anchor.StateBackendType != kind || anchor.StateConfigurationDigest != digest {
		return NewErrConflict("Native-first Runner custody changed; explicit handoff is required")
	}
	return nil
}

// nativeCustodyAnchor is the Native target the custody chain starts with: the
// hand-over's, else the first non-absent admission's. Nil means nothing has
// claimed custody yet.
func nativeCustodyAnchor(ctx context.Context, tx Tx, env *Environment) (*NativeExecutionTargetReference, error) {
	var encoded []byte
	err := tx.QueryRowContext(ctx, `SELECT native_target FROM environment_custody_handoffs WHERE org_id=$1 AND environment_uuid=$2`, env.OrgId, env.Uuid).Scan(&encoded)
	if err == nil {
		var handedOver NativeExecutionTargetReference
		if json.Unmarshal(encoded, &handedOver) != nil {
			return nil, NewErrConflict("Native-first Environment custody history cannot be verified")
		}
		return &handedOver, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	err = tx.QueryRowContext(ctx, `SELECT intent FROM deployment_admission_guards
  WHERE org_id=$1 AND environment_uuid=$2 AND outcome IS DISTINCT FROM 'absent'
  ORDER BY epoch LIMIT 1`, env.OrgId, env.Uuid).Scan(&encoded)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var prior DeploymentAdmission
	if json.Unmarshal(encoded, &prior) != nil || validateDeploymentAdmission(prior) != nil || prior.NativeTarget == nil ||
		prior.OrgID != env.OrgId || prior.ProjectUUID != env.ProjectUuid || prior.EnvironmentUUID != env.Uuid {
		return nil, NewErrConflict("Native-first Environment custody history cannot be verified")
	}
	return prior.NativeTarget, nil
}
