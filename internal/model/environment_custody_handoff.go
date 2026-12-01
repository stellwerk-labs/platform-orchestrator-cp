package model

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/stellwerk-labs/platform-orchestrator-cp/internal/opt"
	"github.com/stellwerk-labs/platform-orchestrator-cp/shared/v3/genclient"
)

// Codes of a refused custody hand-over, one per precondition. Unsettled
// admission work refuses with EnvironmentBusy, as it does for admissions.
const (
	CustodyHandoffDifferent          = "already_handed_over_differently"
	CustodyHandoffNotActive          = "environment_not_active"
	CustodyHandoffAlreadyNativeFirst = "environment_already_native_first"
	CustodyHandoffPluginOperation    = "plugin_operation_open"
	CustodyHandoffRunnerDiffers      = "current_runner_differs"
	CustodyHandoffRulesDiffer        = "rules_do_not_select_target"
	CustodyHandoffTargetUnqualified  = "target_not_qualified"
	CustodyHandoffStateDiffers       = "state_configuration_differs"
)

const maxCustodyHandoffReasonLength = 1000

// EnvironmentCustodyHandoff moves an Environment from its current Runner to
// one Native registration on the same state configuration. The record is the
// custody chain's new anchor: the Native admission checks start here instead
// of at the first admission, whose job-Runner history they cannot verify.
type EnvironmentCustodyHandoff struct {
	OrgID           string
	HandoffID       uuid.UUID
	ProjectUUID     uuid.UUID
	EnvironmentUUID uuid.UUID
	FromRunnerUUID  uuid.UUID
	NativeTarget    NativeExecutionTargetReference
	ActorID         uuid.UUID
	Reason          string
	// Core records these with the hand-over.
	FromRunnerID   string
	AdmissionEpoch int64
	CreatedAt      time.Time
}

// NativeRunnerSelection returns the one Native registration the Runner rules
// select for env, or nil when they select none.
type NativeRunnerSelection func(ctx context.Context, tx Tx, env *Environment) (*Runner, error)

// EnvironmentCustodyHandoffResult carries the Environment as a fresh hand-over
// left it. Environment is nil for a replay or a dry run, which change nothing.
type EnvironmentCustodyHandoffResult struct {
	Handoff     EnvironmentCustodyHandoff
	Environment *Environment
	Replayed    bool
}

const environmentCustodyHandoffColumns = `org_id,handoff_id,project_uuid,environment_uuid,from_runner_uuid,native_target,actor_id,reason,from_runner_id,admission_epoch,created_at`

func scanEnvironmentCustodyHandoff(row interface{ Scan(...any) error }) (*EnvironmentCustodyHandoff, error) {
	var h EnvironmentCustodyHandoff
	if err := row.Scan(&h.OrgID, &h.HandoffID, &h.ProjectUUID, &h.EnvironmentUUID, &h.FromRunnerUUID, asJson(&h.NativeTarget), &h.ActorID, &h.Reason, &h.FromRunnerID, &h.AdmissionEpoch, &h.CreatedAt); err != nil {
		return nil, err
	}
	return &h, nil
}

// request is the caller's part of a hand-over, which a replay must repeat.
func (h EnvironmentCustodyHandoff) request() EnvironmentCustodyHandoff {
	h.FromRunnerID, h.AdmissionEpoch, h.CreatedAt = "", 0, time.Time{}
	return h
}

func validateEnvironmentCustodyHandoff(value EnvironmentCustodyHandoff) error {
	if value.OrgID == "" || value.HandoffID == uuid.Nil || value.ProjectUUID == uuid.Nil || value.EnvironmentUUID == uuid.Nil ||
		value.FromRunnerUUID == uuid.Nil || value.ActorID == uuid.Nil {
		return NewErrBadRequest("hand-over requires exact organization, identity, Environment, current Runner and actor")
	}
	if strings.TrimSpace(value.Reason) == "" || utf8.RuneCountInString(value.Reason) > maxCustodyHandoffReasonLength {
		return NewErrBadRequest("hand-over requires a reason of 1 to 1000 characters")
	}
	return nil
}

// ReplayEnvironmentCustodyHandoff returns the stored record of an identical
// earlier request, or nil when there is none. The Data Plane repeats a
// hand-over it could not confirm, so a replay needs no current authority.
func ReplayEnvironmentCustodyHandoff(ctx context.Context, db Databaser, value EnvironmentCustodyHandoff) (*EnvironmentCustodyHandoff, error) {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	return replayEnvironmentCustodyHandoff(ctx, tx, value)
}

func replayEnvironmentCustodyHandoff(ctx context.Context, tx Tx, value EnvironmentCustodyHandoff) (*EnvironmentCustodyHandoff, error) {
	rows, err := tx.QueryContext(ctx, `SELECT `+environmentCustodyHandoffColumns+` FROM environment_custody_handoffs
 WHERE org_id=$1 AND (handoff_id=$2 OR environment_uuid=$3)`, value.OrgID, value.HandoffID, value.EnvironmentUUID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var replayed *EnvironmentCustodyHandoff
	for rows.Next() {
		stored, err := scanEnvironmentCustodyHandoff(rows)
		if err != nil {
			return nil, err
		}
		if stored.request() != value.request() {
			return nil, ErrConflict{Code: CustodyHandoffDifferent, Message: "the Environment or the hand-over identity already has a different hand-over"}
		}
		replayed = stored
	}
	return replayed, rows.Err()
}

// HandOverEnvironmentCustody checks every precondition and records the
// hand-over in the caller's transaction, which the caller commits unless the
// result is a replay or a dry run. Locks follow the admission order:
// Environment admission lock, provider lifecycle, Environment row, Runners.
func HandOverEnvironmentCustody(ctx context.Context, db Databaser, tx Tx, value EnvironmentCustodyHandoff, dryRun bool, selectRunner NativeRunnerSelection) (*EnvironmentCustodyHandoffResult, error) {
	if err := validateEnvironmentCustodyHandoff(value); err != nil {
		return nil, err
	}
	if err := lockExternalDispatchEnvironment(ctx, tx, value.EnvironmentUUID); err != nil {
		return nil, err
	}
	if err := lockProviderLifecycle(ctx, tx, value.OrgID); err != nil {
		return nil, err
	}
	stored, err := replayEnvironmentCustodyHandoff(ctx, tx, value)
	if err != nil {
		return nil, err
	}
	if stored != nil {
		return &EnvironmentCustodyHandoffResult{Handoff: *stored, Replayed: true}, nil
	}
	env, err := db.GetEnvironmentByUuid(ctx, tx, value.OrgID, value.EnvironmentUUID, GetModeForUpdate)
	if err != nil {
		return nil, err
	}
	if env.ProjectUuid != value.ProjectUUID {
		return nil, NewErrNotFound("environment not found in this Project")
	}
	from, err := checkEnvironmentCustodyHandoff(ctx, db, tx, env, value, selectRunner)
	if err != nil {
		return nil, err
	}
	value.FromRunnerID = from.Id
	if dryRun {
		return &EnvironmentCustodyHandoffResult{Handoff: value}, nil
	}

	if value.AdmissionEpoch, err = advanceEnvironmentAdmissionEpoch(ctx, tx, value.OrgID, value.EnvironmentUUID); err != nil {
		return nil, err
	}
	err = tx.QueryRowContext(ctx, `INSERT INTO environment_custody_handoffs(org_id,handoff_id,project_uuid,environment_uuid,from_runner_uuid,native_target,actor_id,reason,from_runner_id,admission_epoch,superseded_external_dispatches)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,(SELECT COALESCE(jsonb_agg(jsonb_build_object('plugin_id',plugin_id,'operation_id',operation_id,'dispatch_id',dispatch_id)),'[]'::jsonb)
  FROM external_operation_dispatches WHERE org_id=$1 AND intent->>'environment_uuid'=$11 AND state='settled'))
 RETURNING created_at`, value.OrgID, value.HandoffID, value.ProjectUUID, value.EnvironmentUUID, value.FromRunnerUUID, asJson(&value.NativeTarget),
		value.ActorID, value.Reason, value.FromRunnerID, value.AdmissionEpoch, value.EnvironmentUUID.String()).Scan(&value.CreatedAt)
	if isUniqueViolation(err, "environment_custody_handoffs_pkey") {
		return nil, ErrConflict{Code: CustodyHandoffDifferent, Message: "the hand-over identity was used concurrently for another Environment"}
	}
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE envs SET runner_id=$3,native_first_eligible=true,updated_at=$4 WHERE org_id=$1 AND uuid=$2`,
		value.OrgID, value.EnvironmentUUID, value.NativeTarget.RunnerID, time.Now().UTC()); err != nil {
		return nil, err
	}
	if env, err = db.GetEnvironmentByUuid(ctx, tx, value.OrgID, value.EnvironmentUUID, GetModeDefault); err != nil {
		return nil, err
	}
	return &EnvironmentCustodyHandoffResult{Handoff: value, Environment: env}, nil
}

// checkEnvironmentCustodyHandoff refuses with the code of the first failed
// precondition and otherwise returns the Runner the Environment leaves.
func checkEnvironmentCustodyHandoff(ctx context.Context, db Databaser, tx Tx, env *Environment, value EnvironmentCustodyHandoff, selectRunner NativeRunnerSelection) (*Runner, error) {
	if env.Status != EnvironmentStatusActive {
		return nil, ErrConflict{Code: CustodyHandoffNotActive, Message: "hand-over requires an active Environment"}
	}
	if env.NativeFirstEligible {
		return nil, ErrConflict{Code: CustodyHandoffAlreadyNativeFirst, Message: "the Environment is already Native-first"}
	}
	// The two barriers of checkExternalDispatchBarrier, told apart because an
	// open plugin operation needs the operator, not a retry.
	var unsettled, dispatched bool
	if err := tx.QueryRowContext(ctx, `SELECT
 EXISTS(SELECT 1 FROM deployment_admission_guards WHERE org_id=$1 AND environment_uuid=$2 AND outcome IS NULL),
 EXISTS(SELECT 1 FROM external_operation_dispatches WHERE org_id=$1 AND intent->>'environment_uuid'=$3 AND state <> 'settled')`,
		env.OrgId, env.Uuid, env.Uuid.String()).Scan(&unsettled, &dispatched); err != nil {
		return nil, err
	}
	if unsettled {
		return nil, ErrConflict{Code: EnvironmentBusy, Message: "Environment has an unresolved ordinary Deployment admission"}
	}
	if dispatched {
		return nil, ErrConflict{Code: CustodyHandoffPluginOperation, Message: "Environment has an unresolved plugin Deployment dispatch"}
	}
	if !env.RunnerId.IsSet() {
		return nil, ErrConflict{Code: CustodyHandoffRunnerDiffers, Message: "the Environment has no Runner to hand over from"}
	}
	// Read without locking: a legacy Runner's deletion can wait on this row.
	from, err := db.GetRunner(ctx, tx, env.OrgId, env.RunnerId.Must(), GetModeDefault)
	if err != nil {
		return nil, err
	}
	if from.Uuid != value.FromRunnerUUID {
		return nil, ErrConflict{Code: CustodyHandoffRunnerDiffers, Message: "the Environment's current Runner is not the one the hand-over names"}
	}
	selected, err := selectRunner(ctx, tx, env)
	if conflict, ok := IsErrConflict(err); ok {
		return nil, ErrConflict{Code: CustodyHandoffRulesDiffer, Message: conflict.Message}
	}
	if err != nil {
		return nil, err
	}
	if selected == nil || selected.Uuid != value.NativeTarget.RunnerUUID || selected.Id != value.NativeTarget.RunnerID {
		return nil, ErrConflict{Code: CustodyHandoffRulesDiffer, Message: "Runner rules do not select exactly the target Native Runner"}
	}
	// The Environment as the hand-over leaves it, checked as its next admission will be.
	handedOver := *env
	handedOver.RunnerId, handedOver.NativeFirstEligible = opt.Of(selected.Id), true
	if _, err := checkNativeExecutionTarget(ctx, db, tx, &handedOver, &value.NativeTarget); err != nil {
		if conflict, ok := IsErrConflict(err); ok {
			return nil, ErrConflict{Code: CustodyHandoffTargetUnqualified, Message: conflict.Message}
		}
		return nil, err
	}
	state, err := json.Marshal(from.StateStorageConfiguration)
	if err != nil {
		return nil, err
	}
	kind, digest, err := genclient.StateStorageConfigurationDigest(state)
	if err != nil || string(kind) != from.StateStorageType || string(kind) != value.NativeTarget.StateBackendType || digest != value.NativeTarget.StateConfigurationDigest {
		return nil, ErrConflict{Code: CustodyHandoffStateDiffers, Message: "the current Runner's state configuration differs from the target's or cannot be verified"}
	}
	return from, nil
}
