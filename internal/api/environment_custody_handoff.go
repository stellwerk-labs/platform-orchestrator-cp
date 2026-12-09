package api

import (
	"context"
	"database/sql"

	"github.com/pkg/errors"
	"github.com/stellwerk-labs/golib/hlogger"
	"github.com/stellwerk-labs/golib/hmessaging/reliableoutbox"
	iamapi "github.com/stellwerk-labs/platform-orchestrator-iam/shared/genclient"
	"go.uber.org/zap"

	"github.com/stellwerk-labs/platform-orchestrator-cp/internal/events"
	"github.com/stellwerk-labs/platform-orchestrator-cp/internal/logging"
	"github.com/stellwerk-labs/platform-orchestrator-cp/internal/model"
	"github.com/stellwerk-labs/platform-orchestrator-cp/internal/ref"
	"github.com/stellwerk-labs/platform-orchestrator-cp/shared/v3/genevents"
)

// HandOverEnvironmentCustody commits the hand-over the Data Plane prepared
// under its own Environment lock. Core's record is the truth both sides
// recover from.
func (s *Server) HandOverEnvironmentCustody(ctx context.Context, request HandOverEnvironmentCustodyRequestObject) (HandOverEnvironmentCustodyResponseObject, error) {
	if err := s.deploymentAdmissionCaller(ctx, request.OrgId); err != nil {
		return nil, err
	}
	if request.Body == nil {
		return nil, pluginBoundaryError(400, "deployment_admission_invalid", "An exact hand-over request is required.")
	}
	body := request.Body
	dryRun := ref.DerefOr(body.DryRun, false)
	value := model.EnvironmentCustodyHandoff{
		OrgID: request.OrgId, HandoffID: request.HandoffId, ProjectUUID: body.ProjectUuid, EnvironmentUUID: body.EnvironmentUuid,
		FromRunnerUUID: body.FromRunnerUuid, NativeTarget: pipelineJSON[model.NativeExecutionTargetReference](body.NativeTarget),
		ActorID: body.ActorId, Reason: body.Reason,
	}
	// The Data Plane repeats a hand-over it could not confirm and must learn
	// Core's answer even if the actor has lost the permission since.
	stored, err := model.ReplayEnvironmentCustodyHandoff(ctx, s.Database, value)
	if err != nil {
		return nil, deploymentAdmissionModelError(err)
	}
	if stored != nil {
		return HandOverEnvironmentCustody200JSONResponse(custodyHandoffToAPI(*stored, true, dryRun)), nil
	}
	if err := s.pluginAuthorize(ctx, value.ActorID, []iamapi.ResourcePermissionCheck{orgCheck(request.OrgId, PermissionRunnerWrite)}); err != nil {
		return nil, err
	}

	logger := hlogger.TraceScopedLoggerFromCtx(s.Logger, ctx)
	tx, err := s.Database.BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.Wrap(err, "failed to begin transaction")
	}
	defer func() {
		if err := tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
			logger.Error("failed to rollback transaction", zap.Error(err))
		}
	}()
	result, err := model.HandOverEnvironmentCustody(ctx, s.Database, tx, value, dryRun, s.selectNativeFirstRunner)
	if err != nil {
		return nil, deploymentAdmissionModelError(err)
	}
	if result.Replayed || dryRun {
		return HandOverEnvironmentCustody200JSONResponse(custodyHandoffToAPI(result.Handoff, result.Replayed, dryRun)), nil
	}
	env := result.Environment
	messages, err := s.Database.InsertPendingEventMessages(ctx, tx, events.AsMessages(events.CloudEvent[any]{
		Type: genevents.IoPlatformOrchestratorEnvironmentUpdated,
		Time: env.UpdatedAt,
		Data: envEventFromDbModel(env),
	}))
	if err != nil {
		return nil, errors.Wrap(err, "failed to insert pending event messages")
	}
	if err := tx.Commit(); err != nil {
		return nil, errors.Wrap(err, "failed to commit transaction")
	}
	logger.Info("environment custody handed over", logging.ZapEnvUuid(env.Uuid), logging.ZapRunnerId(env.RunnerId.Must()))
	reliableoutbox.OptimisticPublish(ctx, logger, s.Database.AsReliableOutboxStore(), s.Publisher, messages)
	return HandOverEnvironmentCustody201JSONResponse(custodyHandoffToAPI(result.Handoff, false, false)), nil
}

func (s *Server) selectNativeFirstRunner(ctx context.Context, tx model.Tx, env *model.Environment) (*model.Runner, error) {
	return s.nativeFirstEnvironmentRunner(ctx, tx, env.OrgId, env.ProjectId, env.EnvTypeId)
}

func custodyHandoffToAPI(handoff model.EnvironmentCustodyHandoff, replayed, dryRun bool) EnvironmentCustodyHandoff {
	out := EnvironmentCustodyHandoff{
		HandoffId: handoff.HandoffID, ProjectUuid: handoff.ProjectUUID, EnvironmentUuid: handoff.EnvironmentUUID,
		FromRunnerId: handoff.FromRunnerID, FromRunnerUuid: handoff.FromRunnerUUID,
		NativeTarget: pipelineJSON[NativeExecutionTargetReference](handoff.NativeTarget),
		ActorId:      handoff.ActorID, Reason: handoff.Reason, Replayed: replayed, DryRun: dryRun,
	}
	if handoff.AdmissionEpoch > 0 {
		out.AdmissionEpoch, out.CreatedAt = &handoff.AdmissionEpoch, &handoff.CreatedAt
	}
	return out
}
