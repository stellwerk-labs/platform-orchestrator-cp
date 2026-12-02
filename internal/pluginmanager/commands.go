package pluginmanager

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/stellwerk-labs/platform-orchestrator-cp/internal/model"
	"github.com/stellwerk-labs/platform-orchestrator-cp/internal/moduleversions"
	"github.com/stellwerk-labs/platform-orchestrator-cp/internal/pluginentitlements"
	"github.com/stellwerk-labs/platform-orchestrator-cp/internal/plugins"
)

// Command carries what every operator write needs: who, an idempotency key,
// the revision the operator decided on and why.
type Command struct {
	Actor            uuid.UUID
	IdempotencyKey   string
	ExpectedRevision int64
	Reason           string
	RequestID        string
}

// Package is a package as of a Plugin Manager revision.
type Package struct {
	model.PluginPackage
	Revision int64 `json:"revision"`
}

// Installation is an installation as of a Plugin Manager revision, with what
// Core derives from it.
type Installation struct {
	model.PluginInstallation
	// Availability is derived from the state: available while active,
	// not_enabled (safety-only) while disabled, unavailable while installed
	// and not yet proven by the running plugin, not_installed once
	// uninstalled or purged.
	Availability plugins.AvailabilityState `json:"availability"`
	// Diagnostic explains why the plugin's last status does not prove the
	// package Core is to serve.
	Diagnostic *Diagnostic `json:"diagnostic,omitempty"`
	// PendingOrganizations are the active organizations without an
	// enablement while the installation serves all organizations: Core could
	// not enable them when they were created, because the plugin host was off
	// or the organization limit was reached. Setting mode all again enables
	// them.
	PendingOrganizations []string `json:"pending_organizations,omitempty"`
	// Entitlement is the licence of an installation whose served package
	// requires one.
	Entitlement *InstallationEntitlement `json:"entitlement,omitempty"`
	Revision    int64                    `json:"revision"`
}

// Trust sources of an installation's licences.
const (
	// TrustSourcePackage: the served package brings the licence trust of its
	// plugin, which replaces the operator's trust file.
	TrustSourcePackage = "package"
	// TrustSourceOperatorFile: the operator's trust file.
	TrustSourceOperatorFile = "operator_file"
)

// InstallationEntitlement is the licence of an installation. Each enablement
// shows the grant that covers its organization.
type InstallationEntitlement struct {
	// TrustSource names the trust the installation's licences are verified
	// against.
	TrustSource string `json:"trust_source"`
	// InstallationGrant is the current installation-wide grant, absent
	// without one.
	InstallationGrant *model.PluginEntitlementGrantStatus `json:"installation_grant,omitempty"`
	// EnabledOrganizations counts the enabled enablements, which the
	// installation-wide grant's organization limit caps.
	EnabledOrganizations int `json:"enabled_organizations"`
}

// BundleImport reports an entitlement bundle import.
type BundleImport struct {
	pluginentitlements.BundleImport
	Revision int64 `json:"revision"`
}

// Action is an installation-wide lifecycle step.
type Action string

const (
	// ActionActivate serves the package registrations of an installed
	// installation once its running plugin proves the recorded package.
	ActionActivate Action = "activate"
	// ActionDisable keeps an active installation safety-only.
	ActionDisable Action = "disable"
	// ActionEnable returns a disabled installation to active.
	ActionEnable Action = "enable"
	// ActionUninstall removes the registrations and organization enablements
	// and keeps the installation UUID, its licence binding and the plugin's
	// data. It is refused while Core holds safety work of the plugin.
	ActionUninstall Action = "uninstall"
	// ActionReinstall returns an uninstalled installation, with its UUID, to
	// installed.
	ActionReinstall Action = "reinstall"
	// ActionPurge retires an uninstalled installation and its UUID for good.
	ActionPurge Action = "purge"
)

var manifestDigest = regexp.MustCompile(`^[0-9a-f]{64}$`)

// Command payloads identify a request in its idempotency fingerprint.
type installationPayload struct {
	InstallationID uuid.UUID `json:"installation_id"`
}

type upgradePayload struct {
	InstallationID uuid.UUID `json:"installation_id"`
	PackageSHA256  string    `json:"package_sha256"`
}

type identityPayload struct {
	InstallationID     uuid.UUID `json:"installation_id"`
	ServiceUserID      string    `json:"service_user_id"`
	AdmissionCheckerID string    `json:"admission_checker_id"`
}

type enablementPayload struct {
	InstallationID   uuid.UUID         `json:"installation_id"`
	OrgID            string            `json:"org_id"`
	State            string            `json:"state,omitempty"`
	Timezone         string            `json:"timezone,omitempty"`
	ApprovalPolicies map[string]string `json:"approval_policies,omitempty"`
}

func invalid(code string, err error) error {
	return model.ErrBadRequest{Code: code, Message: err.Error()}
}

func stateConflict(message string) error {
	return model.ErrConflict{Code: "plugin_installation_state", Message: message}
}

// execute runs a command and decodes the stored response into result, so a
// first response and its replay take the same path.
func (m *Manager) execute(ctx context.Context, command Command, name string, payload any, mutate func(context.Context, model.Tx) (*model.PluginManagerChange, error), respond func(context.Context, model.Tx, int64) (any, error), result any) error {
	encoded, err := json.Marshal(struct {
		Payload          any    `json:"payload"`
		ExpectedRevision int64  `json:"expected_revision"`
		Reason           string `json:"reason"`
	}{payload, command.ExpectedRevision, command.Reason})
	if err != nil {
		return err
	}
	response, err := model.ExecutePluginManagerCommand(ctx, m.db, model.PluginManagerCommand{
		Actor: command.Actor, IdempotencyKey: command.IdempotencyKey, Action: name, Fingerprint: fmt.Sprintf("%s:sha256:%x", name, sha256.Sum256(encoded)),
		ExpectedRevision: command.ExpectedRevision, Reason: command.Reason, RequestID: command.RequestID,
	}, mutate, respond)
	if err != nil {
		return err
	}
	// This replica serves the change at once; the others within one interval.
	if err := m.Refresh(ctx); err != nil {
		m.logger.Error("Plugin Manager snapshot refresh after a command failed", zap.Error(err))
	}
	return json.Unmarshal(response, result)
}

func (m *Manager) respondInstallation(id uuid.UUID) func(context.Context, model.Tx, int64) (any, error) {
	return func(ctx context.Context, tx model.Tx, revision int64) (any, error) {
		installation, err := model.GetPluginInstallation(ctx, tx, id, false)
		if err != nil {
			return nil, err
		}
		return m.describe(ctx, tx, installation, revision)
	}
}

// describe derives availability, the licence, the pending organizations and
// the status diagnostic of an installation.
func (m *Manager) describe(ctx context.Context, tx model.Tx, installation model.PluginInstallation, revision int64) (Installation, error) {
	result := Installation{PluginInstallation: installation, Availability: plugins.StateUnavailable, Revision: revision}
	switch installation.State {
	case model.PluginInstallationActive:
		result.Availability = plugins.StateAvailable
	case model.PluginInstallationDisabled:
		result.Availability = plugins.StateNotEnabled
	case model.PluginInstallationPurged:
		result.Availability = plugins.StateNotInstalled
		return result, nil
	case model.PluginInstallationUninstalled:
		// An uninstalled installation keeps its UUID and with it its licence.
		result.Availability = plugins.StateNotInstalled
		return result, m.describeEntitlement(ctx, tx, &result)
	}
	if err := m.describeEntitlement(ctx, tx, &result); err != nil {
		return result, err
	}
	pending, err := pendingOrganizations(ctx, tx, installation)
	if err != nil {
		return result, err
	}
	result.PendingOrganizations = pending
	if installation.Observation == nil {
		return result, nil
	}
	pkg, err := model.GetPluginPackage(ctx, tx, cmp.Or(installation.TargetPackageSHA256, installation.PackageSHA256))
	if err != nil {
		return result, err
	}
	manifest, err := plugins.DecodeManifest(pkg.Manifest)
	if err != nil {
		return result, err
	}
	result.Diagnostic = diagnose(installation.Observation, installation.InstallationID, pkg.ManifestSHA256, manifest.MigrationGeneration)
	return result, nil
}

// describeEntitlement adds the licence of an installation whose served
// package requires one: the installation-wide grant and the number of
// enabled organizations its limit counts, and on each enablement the grant
// that covers its organization, its own or else the installation-wide one.
func (m *Manager) describeEntitlement(ctx context.Context, tx model.Tx, result *Installation) error {
	pkg, err := model.GetPluginPackage(ctx, tx, result.PackageSHA256)
	if err != nil {
		return err
	}
	manifest, err := plugins.DecodeManifest(pkg.Manifest)
	if err != nil {
		return err
	}
	if manifest.Entitlement == nil || manifest.Entitlement.Mode != plugins.EntitlementRequired {
		return nil
	}
	packageTrust, err := pluginentitlements.ProvenTrust(result.PluginInstallation, pkg)
	if err != nil {
		m.logger.Error("Plugin licence trust was not applied; the plugin's grants show untrusted", zap.String("plugin", result.PluginID), zap.Error(err))
	}
	grants, err := m.entitlements.GrantStatuses(ctx, tx, result.InstallationID, result.PluginID, manifest.Entitlement.Features, packageTrust)
	if err != nil {
		return err
	}
	result.Entitlement = &InstallationEntitlement{TrustSource: TrustSourceOperatorFile, EnabledOrganizations: enabledOrganizations(result.Organizations)}
	if packageTrust != nil {
		result.Entitlement.TrustSource = TrustSourcePackage
	}
	if grant, found := grants[""]; found {
		result.Entitlement.InstallationGrant = &grant
	}
	organizations := slices.Clone(result.Organizations)
	for i := range organizations {
		grant, found := grants[organizations[i].OrgID]
		if !found || model.PluginEntitlementFallback(grant.State, grants[""].State) {
			grant, found = grants[""]
		}
		if found {
			organizations[i].EntitlementGrant = &grant
		}
	}
	result.Organizations = organizations
	return nil
}

// enabledOrganizations counts the enabled enablements.
func enabledOrganizations(enablements []model.PluginEnablement) int {
	count := 0
	for _, enablement := range enablements {
		if enablement.State == model.PluginEnablementEnabled {
			count++
		}
	}
	return count
}

// checkOrganizationLimit refuses a change that enables added more
// organizations of the installation than its installation-wide grant allows.
// A disabled enablement does not count; an organization with a grant of its
// own counts like every other, because the limit caps the organizations the
// installation serves.
func checkOrganizationLimit(ctx context.Context, tx model.Tx, installation model.PluginInstallation, added int) error {
	if added == 0 {
		return nil
	}
	limit, err := model.PluginOrganizationLimit(ctx, tx, installation.InstallationID, installation.PluginID)
	if err != nil || limit == 0 {
		return err
	}
	enabled := enabledOrganizations(installation.Organizations)
	if int64(enabled)+int64(added) <= limit {
		return nil
	}
	return model.ErrConflict{Code: "plugin_organization_limit", Message: fmt.Sprintf(
		"The installation-wide licence allows %d enabled organizations; %d are enabled and the change would enable %d more. Import a grant with a higher limit or disable an organization first.", limit, enabled, added)}
}

// PushPackage registers an immutable package, optionally with its plugin
// manifest (pluginManifest, nil without it), the exact bytes whose SHA-256 is
// digest. Pushing the same digest and manifest again changes nothing, except
// that it attaches the plugin manifest to a package registered without it.
// Once a package of the plugin has its plugin manifest, a new package needs
// one too: without it the plugin's next version would fall back to the
// operator's trust file, which may still trust a key the publisher dropped.
func (m *Manager) PushPackage(ctx context.Context, command Command, digest string, raw json.RawMessage, pluginManifest []byte) (Package, error) {
	manifest, err := plugins.DecodeManifest(raw)
	if err != nil {
		return Package{}, invalid("plugin_manifest_invalid", err)
	}
	if err := manifest.Validate(); err != nil {
		return Package{}, invalid("plugin_manifest_invalid", err)
	}
	if !manifestDigest.MatchString(digest) {
		return Package{}, invalid("plugin_manifest_invalid", fmt.Errorf("the manifest digest must be a lowercase SHA-256 hex string"))
	}
	payload := map[string]any{"manifest_sha256": digest, "manifest": manifest}
	if pluginManifest != nil {
		if err := plugins.ValidatePluginManifest(pluginManifest, digest, manifest); err != nil {
			return Package{}, invalid("plugin_package_manifest_invalid", err)
		}
		payload["plugin_manifest"] = pluginManifest
	}
	canonical, err := json.Marshal(manifest)
	if err != nil {
		return Package{}, err
	}
	var result Package
	err = m.execute(ctx, command, "plugin_package.push", payload,
		func(ctx context.Context, tx model.Tx) (*model.PluginManagerChange, error) {
			existing, err := model.GetPluginPackage(ctx, tx, digest)
			if err == nil {
				stored, err := plugins.DecodeManifest(existing.Manifest)
				if err != nil {
					return nil, err
				}
				if same, err := equalJSON(stored, manifest); err != nil || !same {
					return nil, conflictOr(err, model.ErrConflict{Code: "plugin_package_conflict", Message: "The manifest digest is already registered with a different manifest."})
				}
				// Bytes of this digest are the package's own, so they attach.
				if pluginManifest == nil || existing.PluginManifest != nil {
					return nil, nil
				}
				if err := model.AttachPluginManifest(ctx, tx, digest, pluginManifest); err != nil {
					return nil, err
				}
				attached, err := model.GetPluginPackage(ctx, tx, digest)
				return &model.PluginManagerChange{Action: "plugin_package.push", Before: existing, After: attached}, err
			}
			if _, missing := model.IsErrNotFound(err); !missing {
				return nil, err
			}
			if pluginManifest == nil {
				required, err := model.PluginManifestRegistered(ctx, tx, manifest.ID)
				if err != nil {
					return nil, err
				}
				if required {
					return nil, model.ErrConflict{Code: "plugin_package_manifest_required", Message: fmt.Sprintf(
						"Packages of plugin %s are registered with their plugin manifest, so this package needs its plugin manifest too. Register it with plugin_manifest, which octl sends from the version that reads the chart's plugin manifest.", manifest.ID)}
				}
			}
			pkg := model.PluginPackage{ManifestSHA256: digest, PluginID: manifest.ID, Version: manifest.Version, Manifest: canonical, PluginManifest: pluginManifest, CreatedBy: command.Actor}
			if err := model.InsertPluginPackage(ctx, tx, pkg); err != nil {
				return nil, err
			}
			created, err := model.GetPluginPackage(ctx, tx, digest)
			return &model.PluginManagerChange{Action: "plugin_package.push", After: created}, err
		},
		func(ctx context.Context, tx model.Tx, revision int64) (any, error) {
			pkg, err := model.GetPluginPackage(ctx, tx, digest)
			return Package{PluginPackage: pkg, Revision: revision}, err
		}, &result)
	return result, err
}

func equalJSON(a, b any) (bool, error) {
	left, err := json.Marshal(a)
	if err != nil {
		return false, err
	}
	right, err := json.Marshal(b)
	return string(left) == string(right), err
}

func conflictOr(err error, conflict error) error {
	if err != nil {
		return err
	}
	return conflict
}

// CreateInstallation installs a package. Core assigns the immutable
// installation UUID; a replay of the command returns the same one.
func (m *Manager) CreateInstallation(ctx context.Context, command Command, packageDigest, backend, uiOrigin string) (Installation, error) {
	id := uuid.New()
	var result Installation
	err := m.execute(ctx, command, "plugin_installation.create", map[string]string{"package_sha256": packageDigest, "backend_url": backend, "ui_origin": uiOrigin},
		func(ctx context.Context, tx model.Tx) (*model.PluginManagerChange, error) {
			pkg, err := model.GetPluginPackage(ctx, tx, packageDigest)
			if err != nil {
				return nil, err
			}
			manifest, err := plugins.DecodeManifest(pkg.Manifest)
			if err != nil {
				return nil, err
			}
			if err := plugins.ValidateEndpoints(manifest, backend, uiOrigin, m.allowDevelopmentHTTP); err != nil {
				return nil, invalid("plugin_installation_invalid", err)
			}
			installation := model.PluginInstallation{InstallationID: id, PluginID: pkg.PluginID, PackageSHA256: pkg.ManifestSHA256, State: model.PluginInstallationInstalled,
				BackendURL: backend, UIOrigin: uiOrigin, CreatedBy: command.Actor}
			if err := model.InsertPluginInstallation(ctx, tx, installation); err != nil {
				return nil, err
			}
			created, err := model.GetPluginInstallation(ctx, tx, id, false)
			return &model.PluginManagerChange{Action: "plugin_installation.create", InstallationID: id, After: created}, err
		}, m.respondInstallation(id), &result)
	return result, err
}

// SetIdentity records the plugin service user and admission checker before
// activation. Recording the same identities again changes nothing.
func (m *Manager) SetIdentity(ctx context.Context, command Command, id uuid.UUID, serviceUser, admissionChecker string) (Installation, error) {
	var result Installation
	err := m.execute(ctx, command, "plugin_installation.identity", identityPayload{InstallationID: id, ServiceUserID: serviceUser, AdmissionCheckerID: admissionChecker},
		func(ctx context.Context, tx model.Tx) (*model.PluginManagerChange, error) {
			before, manifest, err := m.lockInstallation(ctx, tx, id)
			if err != nil {
				return nil, err
			}
			if err := plugins.ValidateServiceIdentities(manifest, serviceUser, admissionChecker); err != nil {
				return nil, invalid("plugin_installation_invalid", err)
			}
			if before.ServiceUserID == serviceUser && before.AdmissionCheckerID == admissionChecker {
				return nil, nil
			}
			if before.State != model.PluginInstallationInstalled {
				return nil, stateConflict("Service identities are recorded before activation.")
			}
			after := before
			after.ServiceUserID, after.AdmissionCheckerID = serviceUser, admissionChecker
			if err := model.UpdatePluginInstallation(ctx, tx, after, command.Actor); err != nil {
				return nil, err
			}
			return m.installationChange(ctx, tx, "plugin_installation.identity", before, "")
		}, m.respondInstallation(id), &result)
	return result, err
}

// Transition applies an installation-wide lifecycle step. A step whose
// target state already holds changes nothing.
func (m *Manager) Transition(ctx context.Context, command Command, id uuid.UUID, action Action) (Installation, error) {
	if action == ActionActivate {
		return m.activate(ctx, command, id)
	}
	var result Installation
	err := m.execute(ctx, command, "plugin_installation."+string(action), installationPayload{InstallationID: id},
		func(ctx context.Context, tx model.Tx) (*model.PluginManagerChange, error) {
			before, _, err := m.lockInstallation(ctx, tx, id)
			if err != nil {
				return nil, err
			}
			after := before
			switch action {
			case ActionDisable, ActionEnable:
				target := map[Action]string{ActionDisable: model.PluginInstallationDisabled, ActionEnable: model.PluginInstallationActive}[action]
				if before.State == target {
					return nil, nil
				}
				if before.State != model.PluginInstallationActive && before.State != model.PluginInstallationDisabled {
					return nil, stateConflict("Activate the installation first.")
				}
				after.State = target
			case ActionUninstall:
				switch before.State {
				case model.PluginInstallationUninstalled:
					return nil, nil
				case model.PluginInstallationPurged:
					return nil, stateConflict("The installation is purged.")
				}
				if err := uninstall(ctx, tx, &after); err != nil {
					return nil, err
				}
			case ActionReinstall:
				switch before.State {
				case model.PluginInstallationInstalled:
					return nil, nil
				case model.PluginInstallationUninstalled:
					after.State = model.PluginInstallationInstalled
				default:
					return nil, stateConflict("Only an uninstalled installation is reinstalled.")
				}
			case ActionPurge:
				switch before.State {
				case model.PluginInstallationPurged:
					return nil, nil
				case model.PluginInstallationUninstalled:
					after.State = model.PluginInstallationPurged
				default:
					return nil, stateConflict("Uninstall the installation before purging it.")
				}
			default:
				return nil, invalid("plugin_manager_request_invalid", fmt.Errorf("unknown installation action %q", action))
			}
			if err := model.UpdatePluginInstallation(ctx, tx, after, command.Actor); err != nil {
				return nil, err
			}
			return m.installationChange(ctx, tx, "plugin_installation."+string(action), before, "")
		}, m.respondInstallation(id), &result)
	return result, err
}

// activate serves the package registrations of an installed installation,
// or completes a pending upgrade. Core first reads the running plugin's
// status, outside the serialised command, and records what it observed. The
// command then refuses with the diagnostic unless the plugin reports exactly
// the installation UUID, the package digest (the upgrade target, if one is
// pending) and its migration generation; a refusal changes nothing, so the
// operator activates again once the plugin runtime caught up.
//
// An upgrade switches package and registrations in one transaction, so every
// replica serves either the predecessor or the successor, never a mix. Until
// then the predecessor stays served through the rolling update of the plugin
// runtime. A disabled installation stays disabled.
func (m *Manager) activate(ctx context.Context, command Command, id uuid.UUID) (Installation, error) {
	current, err := m.Installation(ctx, id)
	if err != nil {
		return Installation{}, err
	}
	var observed *model.PluginStatusObservation
	if awaitsProof(current.PluginInstallation) {
		observation := m.readStatus(ctx, current.BackendURL)
		if err := model.RecordPluginStatusObservation(ctx, m.db, id, observation); err != nil {
			return Installation{}, err
		}
		observed = &observation
	}
	var result Installation
	err = m.execute(ctx, command, "plugin_installation."+string(ActionActivate), installationPayload{InstallationID: id},
		func(ctx context.Context, tx model.Tx) (*model.PluginManagerChange, error) {
			before, manifest, err := m.lockInstallation(ctx, tx, id)
			if err != nil {
				return nil, err
			}
			if !awaitsProof(before) {
				if before.State == model.PluginInstallationActive {
					return nil, nil
				}
				return nil, stateConflict("Only an installed installation or a pending upgrade is activated; a disabled installation is enabled.")
			}
			after := before
			if before.State == model.PluginInstallationInstalled {
				after.State = model.PluginInstallationActive
			}
			if before.TargetPackageSHA256 != "" {
				if manifest, err = m.registrationManifest(ctx, tx, before.TargetPackageSHA256); err != nil {
					return nil, err
				}
				after.PackageSHA256, after.TargetPackageSHA256 = before.TargetPackageSHA256, ""
			}
			if err := m.validateServed(after, manifest); err != nil {
				return nil, err
			}
			if observed == nil {
				return nil, stateConflict("The installation changed while Core read the plugin status. Read it and activate again.")
			}
			if diagnostic := diagnose(observed, id, after.PackageSHA256, manifest.MigrationGeneration); diagnostic != nil {
				return nil, model.ErrConflict{Code: diagnostic.Code, Message: diagnostic.Message}
			}
			rows, err := registrations(manifest)
			if err != nil {
				return nil, err
			}
			if err := model.ReplacePluginRegistrations(ctx, tx, after, rows); err != nil {
				return nil, err
			}
			if err := model.UpdatePluginInstallation(ctx, tx, after, command.Actor); err != nil {
				return nil, err
			}
			return m.installationChange(ctx, tx, "plugin_installation."+string(ActionActivate), before, "")
		}, m.respondInstallation(id), &result)
	if err == nil {
		// An upgrade may declare other capabilities; every enabled
		// organization gets the served package's declarations.
		m.reconcileAfterCommand(ctx, id, "")
	}
	return result, err
}

// uninstall removes the installation's enablements, which pauses their
// resource journals with a gap, and its registrations, unless Core still
// holds safety work of the plugin: its cancel, rollback and read paths stay
// available until no grant, dispatch or Module reservation is left. There is
// no force option.
func uninstall(ctx context.Context, tx model.Tx, installation *model.PluginInstallation) error {
	work, err := model.UnsettledPluginWork(ctx, tx, installation.PluginID)
	if err != nil {
		return err
	}
	if !work.Settled() {
		return model.ErrConflict{Code: "plugin_work_unsettled", Message: fmt.Sprintf("Core still holds safety work of the plugin: %d operation grants not released, %d dispatches not settled, %d Module reservations active. Let the plugin finish, cancel or roll them back, then uninstall.",
			work.Grants, work.Dispatches, work.Reservations)}
	}
	for _, enablement := range installation.Organizations {
		if _, err := model.DeletePluginEnablement(ctx, tx, installation.PluginID, enablement.OrgID); err != nil {
			return err
		}
	}
	installation.Organizations = []model.PluginEnablement{}
	// Opt-outs go with the enablements: a reinstalled installation starts
	// with the operator choosing again.
	installation.OrganizationMode = model.PluginOrganizationsSelected
	if err := model.ReplacePluginRegistrations(ctx, tx, *installation, nil); err != nil {
		return err
	}
	installation.State, installation.TargetPackageSHA256 = model.PluginInstallationUninstalled, ""
	return nil
}

// awaitsProof reports whether an activation has to read the running plugin:
// before the first activation and while an upgrade is pending.
func awaitsProof(installation model.PluginInstallation) bool {
	switch installation.State {
	case model.PluginInstallationInstalled:
		return true
	case model.PluginInstallationActive, model.PluginInstallationDisabled:
		return installation.TargetPackageSHA256 != ""
	}
	return false
}

// Upgrade requests the package the installation is to serve next. Core keeps
// serving the current package and its registrations until an activation
// reads the target digest from the running plugin; the installation UUID and
// with it the licence binding stay. The target must be a later version of the
// same plugin that Core can serve with the installation's origins,
// identities and approval policies. Requesting the served package withdraws
// a pending upgrade.
func (m *Manager) Upgrade(ctx context.Context, command Command, id uuid.UUID, digest string) (Installation, error) {
	var result Installation
	err := m.execute(ctx, command, "plugin_installation.upgrade", upgradePayload{InstallationID: id, PackageSHA256: digest},
		func(ctx context.Context, tx model.Tx) (*model.PluginManagerChange, error) {
			before, served, err := m.lockInstallation(ctx, tx, id)
			if err != nil {
				return nil, err
			}
			switch before.State {
			case model.PluginInstallationInstalled, model.PluginInstallationActive, model.PluginInstallationDisabled:
			default:
				return nil, stateConflict("Only an installed, active or disabled installation is upgraded.")
			}
			after := before
			switch digest {
			case before.TargetPackageSHA256:
				return nil, nil
			case before.PackageSHA256:
				if before.TargetPackageSHA256 == "" {
					return nil, nil
				}
				after.TargetPackageSHA256 = ""
			default:
				if err := m.validateUpgrade(ctx, tx, before, served, digest); err != nil {
					return nil, err
				}
				after.TargetPackageSHA256 = digest
			}
			if err := model.UpdatePluginInstallation(ctx, tx, after, command.Actor); err != nil {
				return nil, err
			}
			return m.installationChange(ctx, tx, "plugin_installation.upgrade", before, "")
		}, m.respondInstallation(id), &result)
	return result, err
}

// validateUpgrade checks that Core can serve the target package in place of
// the served one. Downgrades are refused: no package declares compatible
// migrations in v1alpha.
func (m *Manager) validateUpgrade(ctx context.Context, tx model.Tx, installation model.PluginInstallation, served plugins.Manifest, digest string) error {
	pkg, err := model.GetPluginPackage(ctx, tx, digest)
	if err != nil {
		return err
	}
	if pkg.PluginID != installation.PluginID {
		return invalid("plugin_upgrade_invalid", fmt.Errorf("the package belongs to plugin %s, not %s", pkg.PluginID, installation.PluginID))
	}
	target, err := plugins.DecodeManifest(pkg.Manifest)
	if err != nil {
		return err
	}
	from, err := moduleversions.ParseVersion(served.Version)
	if err != nil {
		return err
	}
	to, err := moduleversions.ParseVersion(target.Version)
	if err != nil {
		return err
	}
	if to.Compare(from) <= 0 {
		return invalid("plugin_upgrade_invalid", fmt.Errorf("version %s does not follow the served version %s; downgrades are not supported", target.Version, served.Version))
	}
	if target.MigrationGeneration < served.MigrationGeneration {
		return invalid("plugin_upgrade_invalid", fmt.Errorf("migration generation %d precedes the served generation %d", target.MigrationGeneration, served.MigrationGeneration))
	}
	candidate := installation
	candidate.PackageSHA256 = digest
	return m.validateServed(candidate, target)
}

func (m *Manager) registrationManifest(ctx context.Context, tx model.Tx, digest string) (plugins.Manifest, error) {
	pkg, err := model.GetPluginPackage(ctx, tx, digest)
	if err != nil {
		return plugins.Manifest{}, err
	}
	return plugins.DecodeManifest(pkg.Manifest)
}

// validateServed checks that Core can serve the complete installation with
// the registration manifest.
func (m *Manager) validateServed(installation model.PluginInstallation, manifest plugins.Manifest) error {
	item := view(installation, manifest)
	item.RequiredProtocols = manifest.RequiredProtocols
	item.Capabilities, item.Operations, item.ServiceGrants, item.AuthorizationPolicies = manifest.Capabilities, manifest.Operations, manifest.ServiceGrants, manifest.AuthorizationPolicies
	if manifest.UI != nil {
		ui := *manifest.UI
		ui.Origin = installation.UIOrigin
		item.UI = &ui
	}
	if err := plugins.ValidateInstallation(item, m.allowDevelopmentHTTP); err != nil {
		return model.ErrConflict{Code: "plugin_installation_incomplete", Message: "The installation cannot be activated: " + err.Error()}
	}
	// Core creates enablements with the defaults on its own later; they
	// must hold for the served package too.
	if err := manifest.ValidateApprovalPolicies(installation.OrganizationDefaults.ApprovalPolicies); err != nil {
		return model.ErrConflict{Code: "plugin_installation_incomplete", Message: "The installation cannot be activated: default approval policies: " + err.Error()}
	}
	return nil
}

// PutEnablement enables or disables an active installation for one
// organization. The installation's identities are platform principals that
// belong to no organization, so the command never asks IAM about them. Once
// it committed, Core registers the served package's capabilities in IAM for
// the organization; the response shows the registration as of the command.
// Enabling an organization beyond the installation-wide grant's organization
// limit is refused.
func (m *Manager) PutEnablement(ctx context.Context, command Command, id uuid.UUID, org, state, timezone string, approvalPolicies map[string]string) (Installation, error) {
	if approvalPolicies == nil {
		approvalPolicies = map[string]string{}
	}
	var result Installation
	err := m.execute(ctx, command, "plugin_enablement.put", enablementPayload{InstallationID: id, OrgID: org, State: state, Timezone: timezone, ApprovalPolicies: approvalPolicies},
		func(ctx context.Context, tx model.Tx) (*model.PluginManagerChange, error) {
			before, manifest, err := m.lockInstallation(ctx, tx, id)
			if err != nil {
				return nil, err
			}
			if state != model.PluginEnablementEnabled && state != model.PluginEnablementDisabled {
				return nil, invalid("plugin_enablement_invalid", fmt.Errorf("the enablement state must be enabled or disabled"))
			}
			zone, err := plugins.NormalizeTimezone(timezone)
			if err != nil {
				return nil, invalid("plugin_enablement_invalid", err)
			}
			if err := manifest.ValidateApprovalPolicies(approvalPolicies); err != nil {
				return nil, invalid("plugin_enablement_invalid", err)
			}
			if before.State != model.PluginInstallationActive && before.State != model.PluginInstallationDisabled {
				return nil, stateConflict("Activate the installation before enabling an organization.")
			}
			if _, err := m.db.GetOrg(ctx, tx, org); err != nil {
				if _, missing := model.IsErrNotFound(err); missing {
					return nil, model.ErrNotFound{Code: "organization_not_found", Message: "The organization does not exist."}
				}
				return nil, err
			}
			added := 0
			if state == model.PluginEnablementEnabled {
				added = 1
			}
			for _, existing := range before.Organizations {
				if existing.OrgID != org {
					continue
				}
				if existing.State == state && existing.Timezone == zone && maps.Equal(existing.ApprovalPolicies, approvalPolicies) {
					return nil, nil
				}
				if existing.State == model.PluginEnablementEnabled {
					added = 0
				}
			}
			if err := checkOrganizationLimit(ctx, tx, before, added); err != nil {
				return nil, err
			}
			if err := model.PutPluginEnablement(ctx, tx, before, model.PluginEnablement{OrgID: org, State: state, Timezone: zone, ApprovalPolicies: approvalPolicies}, command.Actor); err != nil {
				return nil, err
			}
			return m.installationChange(ctx, tx, "plugin_enablement.put", before, org)
		}, m.respondInstallation(id), &result)
	if err == nil {
		m.reconcileAfterCommand(ctx, id, org)
	}
	return result, err
}

// RemoveEnablement removes an organization's enablement. Its resource event
// journal pauses in the same transaction and later resumes with a gap.
// Removing an absent enablement changes nothing. An installation that serves
// all organizations keeps an enablement for every organization; the
// organization opts out by a disabled one.
func (m *Manager) RemoveEnablement(ctx context.Context, command Command, id uuid.UUID, org string) (Installation, error) {
	var result Installation
	err := m.execute(ctx, command, "plugin_enablement.remove", enablementPayload{InstallationID: id, OrgID: org},
		func(ctx context.Context, tx model.Tx) (*model.PluginManagerChange, error) {
			before, _, err := m.lockInstallation(ctx, tx, id)
			if err != nil {
				return nil, err
			}
			if before.OrganizationMode == model.PluginOrganizationsAll && slices.ContainsFunc(before.Organizations, func(e model.PluginEnablement) bool { return e.OrgID == org }) {
				return nil, model.ErrConflict{Code: "plugin_serves_all_organizations", Message: "The installation serves all organizations. Disable the organization's enablement to opt it out, or set the organization mode to selected first."}
			}
			deleted, err := model.DeletePluginEnablement(ctx, tx, before.PluginID, org)
			if err != nil || !deleted {
				return nil, err
			}
			return m.installationChange(ctx, tx, "plugin_enablement.remove", before, org)
		}, m.respondInstallation(id), &result)
	return result, err
}

// ImportEntitlementBundle imports signed grants and revocations. Grants match
// only bindings of installations enabled for an organization.
func (m *Manager) ImportEntitlementBundle(ctx context.Context, command Command, bundle []byte) (BundleImport, error) {
	var report pluginentitlements.BundleImport
	var result BundleImport
	err := m.execute(ctx, command, "plugin_entitlement_bundle.import", map[string]string{"bundle_sha256": fmt.Sprintf("%x", sha256.Sum256(bundle))},
		func(ctx context.Context, tx model.Tx) (*model.PluginManagerChange, error) {
			var err error
			report, err = m.entitlements.ImportBundle(ctx, tx, bundle, command.Actor.String())
			if err != nil || report.ImportedGrants+report.ImportedRevocations == 0 {
				return nil, err
			}
			return &model.PluginManagerChange{Action: "plugin_entitlement_bundle.import", After: map[string]any{
				"bundle_sha256": fmt.Sprintf("%x", report.Digest), "imported_grants": report.ImportedGrants, "imported_revocations": report.ImportedRevocations,
			}}, nil
		},
		func(_ context.Context, _ model.Tx, revision int64) (any, error) {
			return BundleImport{BundleImport: report, Revision: revision}, nil
		}, &result)
	return result, err
}

// lockInstallation locks the installation and decodes its served package.
func (m *Manager) lockInstallation(ctx context.Context, tx model.Tx, id uuid.UUID) (model.PluginInstallation, plugins.Manifest, error) {
	installation, err := model.GetPluginInstallation(ctx, tx, id, true)
	if err != nil {
		return installation, plugins.Manifest{}, err
	}
	manifest, err := m.registrationManifest(ctx, tx, installation.PackageSHA256)
	return installation, manifest, err
}

func (m *Manager) installationChange(ctx context.Context, tx model.Tx, action string, before model.PluginInstallation, org string) (*model.PluginManagerChange, error) {
	after, err := model.GetPluginInstallation(ctx, tx, before.InstallationID, false)
	if err != nil {
		return nil, err
	}
	return &model.PluginManagerChange{Action: action, InstallationID: before.InstallationID, OrgID: org, Before: before, After: after}, nil
}
