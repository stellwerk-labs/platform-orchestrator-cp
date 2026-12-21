package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"slices"

	"github.com/google/uuid"
	orchestratoriam "github.com/stellwerk-labs/platform-orchestrator-iam/shared/genclient"

	"github.com/stellwerk-labs/platform-orchestrator-cp/internal/model"
	"github.com/stellwerk-labs/platform-orchestrator-cp/internal/plugins"
	"github.com/stellwerk-labs/platform-orchestrator-cp/internal/ref"
)

type pluginResourceCursor struct {
	Org       string    `json:"org"`
	Plugin    string    `json:"plugin"`
	Operation uuid.UUID `json:"operation"`
	Sequence  int64     `json:"sequence"`
}

// pluginOperationServiceGrant authorizes an unattended service call within an
// operation's frozen scope. Event reconciliation remains useful after release;
// callers that need an active grant check its state. Current IAM is still
// required for the original actor.
func (s *Server) pluginOperationServiceGrant(ctx context.Context, org, plugin string, operation uuid.UUID, action string) (*model.ExternalOperationGrant, plugins.Installation, []uuid.UUID, error) {
	item, descriptor, err := s.pluginInstallationCaller(ctx, org, plugin, false)
	if err != nil {
		return nil, item, nil, err
	}
	grant, err := s.getPluginOperationGrant(ctx, org, plugin, operation)
	if err != nil {
		return nil, item, nil, pluginModelError(err)
	}
	policy, ok := item.ServiceGrant(action)
	if !ok || !slices.Contains(grant.Intent.Actions, action) {
		return nil, item, nil, pluginBoundaryError(403, "plugin_service_forbidden", "The frozen operation did not delegate this action.")
	}
	if err := pluginFeatureAllowed(descriptor, policy.RequiredFeature, false, false); err != nil {
		return nil, item, nil, err
	}
	checks := []orchestratoriam.ResourcePermissionCheck{}
	var removed []uuid.UUID
	if policy.Scope == pluginOrganizationScope || len(grant.Intent.Environments) == 0 {
		checks = append(checks, orgCheck(org, policy.Permission))
	} else if action == plugins.ResourceEventsReadAction || action == plugins.InventoryReadAction {
		checks, removed, err = s.pluginReconciliationChecks(ctx, grant, policy.Permission)
		if err != nil {
			return nil, item, nil, err
		}
	} else {
		for _, environment := range grant.Intent.Environments {
			checks = append(checks, environmentCheck(environment.EnvironmentID, policy.Permission))
		}
	}
	if err := s.pluginAuthorize(ctx, grant.ActorID, checks); err != nil {
		return nil, item, nil, err
	}
	return grant, item, removed, nil
}

// The Core grant contains only Environments whose exact UUID and project
// existed when the intent was frozen. Missing rows can inform reconciliation.
// The original actor must still have organization permission for missing
// resources, and IAM independently checks each surviving Environment.
func (s *Server) pluginReconciliationChecks(ctx context.Context, grant *model.ExternalOperationGrant, permission string) ([]orchestratoriam.ResourcePermissionCheck, []uuid.UUID, error) {
	current, err := model.LookupExternalOperationEnvironments(ctx, s.Database, *grant)
	if err != nil {
		return nil, nil, pluginModelError(err)
	}
	checks := make([]orchestratoriam.ResourcePermissionCheck, 0, len(grant.Intent.Environments)+1)
	var removed []uuid.UUID
	for _, target := range grant.Intent.Environments {
		project, exists := current[target.EnvironmentID]
		if !exists {
			removed = append(removed, target.EnvironmentID)
			continue
		}
		if project != target.ProjectID {
			return nil, nil, pluginBoundaryError(403, "plugin_actor_forbidden", "The operation's frozen Environment scope changed.")
		}
		checks = append(checks, environmentCheck(target.EnvironmentID, permission))
	}
	if len(removed) != 0 {
		checks = append(checks, orgCheck(grant.OrgID, permission))
	}
	return checks, removed, nil
}

func (s *Server) ReadPluginResourceEvents(ctx context.Context, request ReadPluginResourceEventsRequestObject) (ReadPluginResourceEventsResponseObject, error) {
	grant, item, removed, err := s.pluginOperationServiceGrant(ctx, request.OrgId, request.PluginId, request.OperationId, plugins.ResourceEventsReadAction)
	if err != nil {
		return nil, err
	}
	cursor := pluginResourceCursor{Org: request.OrgId, Plugin: request.PluginId, Operation: request.OperationId}
	var after *int64
	if request.Params.After != nil && *request.Params.After != "" {
		encoded, err := base64.RawURLEncoding.DecodeString(*request.Params.After)
		var decoded pluginResourceCursor
		if err != nil || json.Unmarshal(encoded, &decoded) != nil || decoded.Org != cursor.Org || decoded.Plugin != cursor.Plugin || decoded.Operation != cursor.Operation || decoded.Sequence < 0 {
			return nil, pluginBoundaryError(400, "plugin_cursor_invalid", "Use a cursor returned for this exact operation.")
		}
		presented := decoded.Sequence
		after = &presented
	}
	events, next, err := model.ReadExtensionResourceEvents(ctx, s.Database, *grant, after, ref.DerefOr(request.Params.Limit, 100), removed...)
	if err != nil {
		return nil, pluginResourceEventError(err)
	}
	encoded, err := json.Marshal(events)
	if err != nil {
		return nil, err
	}
	response := ReadPluginResourceEvents200JSONResponse{OrganizationTimezone: item.OrganizationTimezones[request.OrgId]}
	if err := json.Unmarshal(encoded, &response.Events); err != nil {
		return nil, err
	}
	cursor.Sequence = next
	encoded, err = json.Marshal(cursor)
	if err != nil {
		return nil, err
	}
	response.NextCursor = base64.RawURLEncoding.EncodeToString(encoded)
	return response, nil
}

// pluginResourceEventError keeps an expired cursor distinguishable from an
// ordinary conflict, so a consumer rebuilds its state instead of retrying.
func pluginResourceEventError(err error) error {
	if errors.Is(err, model.ErrExtensionResourceCursorExpired) {
		return pluginBoundaryError(409, "plugin_resource_cursor_expired", "Retention removed resource events after this cursor. Rebuild state from current Core resources, then read again without a cursor.")
	}
	return pluginModelError(err)
}

func (s *Server) PublishPluginEvent(ctx context.Context, request PublishPluginEventRequestObject) (PublishPluginEventResponseObject, error) {
	grant, item, _, err := s.pluginOperationServiceGrant(ctx, request.OrgId, request.PluginId, request.OperationId, "events.publish")
	if err != nil {
		return nil, err
	}
	if request.Body == nil {
		return nil, pluginBoundaryError(400, "plugin_request_invalid", "A complete event publication is required.")
	}
	body := request.Body
	if err := model.PublishExtensionEvent(ctx, s.pluginEffectDatabase(request.OrgId, item, "events.publish", true), *grant, model.ExtensionPublishedEvent{EventID: body.EventId, GrantFence: body.GrantFence, Type: body.Type, OccurredAt: body.OccurredAt, Data: body.Data}); err != nil {
		if errors.Is(err, model.ErrExtensionEventFence) {
			return nil, pluginBoundaryError(409, "plugin_event_stale_fence", "No receipt exists for this event ID and the grant fence changed. Read the current grant before retrying.")
		}
		if errors.Is(err, model.ErrExtensionEventReused) {
			return nil, pluginBoundaryError(409, "plugin_event_id_conflict", "This event ID already identifies a different publication. Replay the original request exactly.")
		}
		return nil, pluginModelError(err)
	}
	return PublishPluginEvent204Response{}, nil
}
