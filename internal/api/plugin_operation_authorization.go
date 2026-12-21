package api

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/google/uuid"
	orchestratoriam "github.com/stellwerk-labs/platform-orchestrator-iam/shared/genclient"

	"github.com/stellwerk-labs/platform-orchestrator-cp/internal/model"
	"github.com/stellwerk-labs/platform-orchestrator-cp/internal/plugins"
	"github.com/stellwerk-labs/platform-orchestrator-cp/internal/ref"
)

func pluginProofFromAPI(proof PluginDelegationProof) plugins.DelegationProof {
	return plugins.DelegationProof{OperationID: proof.OperationId, PathParameters: ref.DerefOr(proof.PathParameters, map[string]string{}), Query: ref.DerefOr(proof.Query, map[string][]string{}), Body: ref.DerefOr(proof.Body, []byte{}), IdempotencyKey: proof.IdempotencyKey, Assertion: proof.Assertion}
}

func (s *Server) GetPluginOperationGrant(ctx context.Context, request GetPluginOperationGrantRequestObject) (GetPluginOperationGrantResponseObject, error) {
	item, descriptor, err := s.pluginInstallationCaller(ctx, request.OrgId, request.PluginId, false)
	if err != nil {
		return nil, err
	}
	grant, err := s.getPluginOperationGrant(ctx, request.OrgId, request.PluginId, request.OperationId)
	if err != nil {
		return nil, pluginModelError(err)
	}
	if item.Licensed() {
		for _, action := range grant.Intent.Actions {
			if err := pluginServiceAllowed(item, descriptor, action, false, false); err != nil {
				return nil, err
			}
		}
	}
	encoded, err := json.Marshal(grant)
	if err != nil {
		return nil, err
	}
	var response GetPluginOperationGrant200JSONResponse
	if err := json.Unmarshal(encoded, &response); err != nil {
		return nil, err
	}
	availability := PluginAvailabilityState(descriptor.State)
	response.Availability = &availability
	response.Entitlement = pluginEntitlementToAPI(descriptor.Entitlement)
	return response, nil
}

func (s *Server) AuthorizePluginOperation(ctx context.Context, request AuthorizePluginOperationRequestObject) (AuthorizePluginOperationResponseObject, error) {
	item, _, err := s.pluginInstallationCaller(ctx, request.OrgId, request.PluginId, false)
	if err != nil {
		return nil, err
	}
	if request.Body == nil {
		return nil, pluginBoundaryError(400, "plugin_request_invalid", "An operation authorization is required.")
	}
	body := request.Body
	proof := pluginProofFromAPI(body.Proof)
	action := "operation." + string(body.Action)
	claims, err := s.PluginGateway.VerifyServiceDelegation(ctx, request.OrgId, request.PluginId, item.ServiceUserID, action, proof)
	if err != nil {
		var denied *plugins.GatewayError
		if errors.As(err, &denied) {
			return nil, pluginBoundaryError(denied.Status, denied.Code, denied.Message)
		}
		return nil, err
	}
	actor, err := uuid.Parse(claims.ActorID)
	if err != nil {
		return nil, pluginBoundaryError(403, "plugin_actor_forbidden", "An authenticated delegated actor is required.")
	}
	command := model.ExternalGrantCommand{OrgID: request.OrgId, PluginID: request.PluginId, OperationID: request.OperationId, ActorID: actor, SourceOperation: proof.OperationID, SourceDigest: claims.BodySHA256, RequestID: claims.RequestID, ExpectedRevision: body.ExpectedRevision, Action: string(body.Action), Reason: body.Reason}
	var intent model.ExternalOperationIntent
	var frozen *model.ExternalOperationGrant
	if body.Intent != nil {
		encoded, err := json.Marshal(body.Intent)
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(encoded, &intent); err != nil {
			return nil, err
		}
		command.Intent = &intent
	} else {
		grant, err := s.getPluginOperationGrant(ctx, request.OrgId, request.PluginId, request.OperationId)
		if err != nil {
			return nil, pluginModelError(err)
		}
		frozen = grant
		intent = grant.Intent
	}
	// Only service actions explicitly delegated by this source API operation may
	// become durable. Permission names come from operator policy, never the body.
	source := item.Operations[slices.IndexFunc(item.Operations, func(op plugins.Operation) bool { return op.ID == proof.OperationID })]
	checks := []orchestratoriam.ResourcePermissionCheck{}
	if body.Action == "recover" {
		var original struct {
			Reason string `json:"reason"`
		}
		if frozen == nil || body.ExpectedRevision != 0 || !source.IsSafety(proof.PathParameters) ||
			proof.PathParameters["operationId"] != request.OperationId.String() ||
			json.Unmarshal(proof.Body, &original) != nil || strings.TrimSpace(original.Reason) != strings.TrimSpace(body.Reason) {
			return nil, pluginBoundaryError(403, "plugin_delegation_forbidden", "Terminal recovery requires the exact operation and reason in the signed safety command.")
		}
	}
	for _, requested := range append([]string{action}, intent.Actions...) {
		policy, exists := item.ServiceGrant(requested)
		if !exists || body.Action == "prepare" && !slices.Contains(source.ServiceActions, requested) {
			return nil, pluginBoundaryError(403, "plugin_service_forbidden", "The source operation cannot authorize the requested service action.")
		}
		if requested != action {
			continue
		}
		if body.Action == "recover" {
			var removed []uuid.UUID
			checks, removed, err = s.pluginReconciliationChecks(ctx, frozen, policy.Permission)
			if err != nil {
				return nil, err
			}
			if len(removed) == 0 {
				checks = append(checks, orgCheck(request.OrgId, policy.Permission))
			}
		} else if policy.Scope == pluginOrganizationScope {
			checks = append(checks, orgCheck(request.OrgId, policy.Permission))
		} else {
			for _, environment := range intent.Environments {
				checks = append(checks, environmentCheck(environment.EnvironmentID, policy.Permission))
			}
		}
	}
	if err := s.pluginAuthorize(ctx, actor, checks); err != nil {
		return nil, err
	}
	// Verification binds the source operation, exact path and permitted service
	// action. A safety command can reactivate its frozen grant for rollback, but
	// preparing a new intent always requires forward entitlement. Every later
	// Core effect independently checks its own action class.
	safety := body.Action != "prepare" && source.IsSafety(proof.PathParameters)
	command.SafetyActivation = body.Action == "activate" && safety
	grant, err := model.ApplyExternalGrantCommand(ctx, s.pluginEffectDatabase(request.OrgId, item, action, safety), command)
	if err != nil {
		return nil, pluginModelError(err)
	}
	encoded, err := json.Marshal(grant)
	if err != nil {
		return nil, err
	}
	var response AuthorizePluginOperation200JSONResponse
	if err := json.Unmarshal(encoded, &response); err != nil {
		return nil, err
	}
	return response, nil
}
