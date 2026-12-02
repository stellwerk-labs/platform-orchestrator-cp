//go:build integration

package api

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/fxamacker/cbor/v2"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/stellwerk-labs/platform-orchestrator-cp/internal/entitlements"
	"github.com/stellwerk-labs/platform-orchestrator-cp/internal/model"
	"github.com/stellwerk-labs/platform-orchestrator-cp/internal/pluginentitlements"
	"github.com/stellwerk-labs/platform-orchestrator-cp/internal/pluginmanager"
	"github.com/stellwerk-labs/platform-orchestrator-cp/internal/plugins"
)

// licenceKey signs licence documents of the issuer development.example with
// one Ed25519 key.
type licenceKey struct {
	kid     string
	private ed25519.PrivateKey
}

func newLicenceKey(t *testing.T, kid string) licenceKey {
	t.Helper()
	_, private, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	return licenceKey{kid: kid, private: private}
}

// sign builds a COSE_Sign1 document with the deterministic CBOR profile Core
// verifies.
func (k licenceKey) sign(t *testing.T, claims map[uint64]any) []byte {
	t.Helper()
	mode, err := cbor.CoreDetEncOptions().EncMode()
	require.NoError(t, err)
	protected, err := mode.Marshal(map[int]any{1: -8, 4: []byte(k.kid)})
	require.NoError(t, err)
	payload, err := mode.Marshal(claims)
	require.NoError(t, err)
	toSign, err := mode.Marshal([]any{"Signature1", protected, []byte{}, payload})
	require.NoError(t, err)
	raw, err := mode.Marshal(cbor.Tag{Number: 18, Content: []any{protected, map[int]any{}, payload, ed25519.Sign(k.private, toSign)}})
	require.NoError(t, err)
	return raw
}

// grant signs a development grant of feature-a for the organization of the
// installation, valid for an hour from base.
func (k licenceKey) grant(t *testing.T, plugin string, installation, organization uuid.UUID, base int64) []byte {
	t.Helper()
	return k.issue(t, uuid.New(), 1, plugin, installation, organization, base)
}

// issue signs the grant with the issuance ID issuance at sequence.
func (k licenceKey) issue(t *testing.T, issuance uuid.UUID, sequence uint64, plugin string, installation, organization uuid.UUID, base int64) []byte {
	t.Helper()
	return k.sign(t, map[uint64]any{1: uint64(1), 2: "grant", 3: "development.example", 4: issuance[:], 5: sequence, 6: plugin, 7: installation[:], 8: organization[:],
		9: []string{"feature-a"}, 10: map[string]uint64{}, 11: uint64(base - 10), 12: uint64(base - 5), 13: uint64(base + 3600), 14: uint64(base + 7200), 15: "development"})
}

// revoke signs the development revocation snapshot sequence of the issuer
// development.example that revokes issuance.
func (k licenceKey) revoke(t *testing.T, sequence uint64, base int64, issuance uuid.UUID) []byte {
	t.Helper()
	return k.sign(t, map[uint64]any{1: uint64(1), 2: "revocations", 3: "development.example", 4: sequence, 5: uint64(base), 6: [][]byte{issuance[:]}, 7: "development"})
}

// trustDocument trusts keys of the issuer development.example for plugin.
func trustDocument(t *testing.T, class entitlements.TrustClass, plugin string, keys ...licenceKey) map[string]any {
	t.Helper()
	trusted := []any{}
	for _, key := range keys {
		der, err := x509.MarshalPKIXPublicKey(key.private.Public())
		require.NoError(t, err)
		trusted = append(trusted, map[string]any{"kid": base64.RawURLEncoding.EncodeToString([]byte(key.kid)), "public_key_pem": string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})),
			"purposes": []string{"grant", "revocation"}, "valid_from": 0, "valid_until": 0})
	}
	return map[string]any{"schema_version": 1, "trust_class": class, "issuers": []any{map[string]any{"id": "development.example", "plugin_ids": []string{plugin}, "keys": trusted}}}
}

// pluginManifestOf is the plugin manifest of item's release that brings
// trust for its plugin.
func pluginManifestOf(t *testing.T, item plugins.Installation, trust map[string]any) []byte {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"schemaVersion": 1, "pluginId": item.ID, "pluginVersion": item.Version, "runtimeProfile": "native-static-v1", "protocolVersion": 1,
		"entitlement": map[string]any{"mode": item.Entitlement.Mode, "features": item.Entitlement.Features, "limits": item.Entitlement.Limits, "trust": trust}})
	require.NoError(t, err)
	return raw
}

// licenceTrustFixture is a Control Plane replica in development mode with
// the operator trust file it was given, none for nil. Its Plugin Manager
// serves the registry that the entitlement adapter decides from.
type licenceTrustFixture struct {
	t        *testing.T
	db       model.Databaser
	acme     uuid.UUID
	base     int64
	registry *plugins.InstallationRegistry
	manager  *pluginmanager.Manager
	server   *Server
	api      *operatorAPI
}

func newLicenceTrustFixture(t *testing.T, trustFile map[string]any) *licenceTrustFixture {
	t.Helper()
	db, _ := pluginDeploymentBoundaryDatabase(t)
	org, err := db.GetOrg(t.Context(), nil, "acme")
	require.NoError(t, err)
	trustPath := ""
	if trustFile != nil {
		encoded, err := json.Marshal(trustFile)
		require.NoError(t, err)
		dir, err := filepath.EvalSymlinks(t.TempDir())
		require.NoError(t, err)
		trustPath = filepath.Join(dir, "trust.json")
		require.NoError(t, os.WriteFile(trustPath, encoded, 0o600))
	}
	base := time.Now().UTC().Truncate(time.Second).Unix()
	adapter, diagnostics, err := pluginentitlements.New(db, entitlements.Development, trustPath, func() time.Time { return time.Unix(base, 0).UTC() })
	require.NoError(t, err)
	require.Empty(t, diagnostics)
	registry := &plugins.InstallationRegistry{Entitlements: adapter}
	iam := operatorIAM(t)
	manager := testPluginManager(t, db, registry, adapter, iam)
	server := &Server{Database: db, PluginManager: manager, PluginEntitlements: adapter, PluginGateway: &plugins.Gateway{Registry: registry}}
	return &licenceTrustFixture{t: t, db: db, acme: org.Uuid, base: base, registry: registry, manager: manager, server: server, api: newOperatorAPI(t, server, iam)}
}

// install installs and activates item for acme under the digest of its
// plugin manifest, registered without the manifest as an older octl does.
func (f *licenceTrustFixture) install(item plugins.Installation, pluginManifest []byte) uuid.UUID {
	f.t.Helper()
	item.ManifestSHA256 = sha256Hex(pluginManifest)
	installed := installPlugin(f.t, f.db, item)
	require.NoError(f.t, f.manager.Refresh(f.t.Context()))
	return uuid.MustParse(installed.InstallationID)
}

// register pushes item's package with its plugin manifest. For a package
// registered without it, this attaches it.
func (f *licenceTrustFixture) register(item plugins.Installation, pluginManifest []byte) string {
	f.t.Helper()
	manifest, err := json.Marshal(item.Manifest())
	require.NoError(f.t, err)
	digest := sha256Hex(pluginManifest)
	decode[PluginPackage](f.t, f.api.call(pluginOperator, http.MethodPost, "/plugin-packages", uuid.NewString(), PluginPackagePush{
		ExpectedRevision: f.api.revision(), Reason: "Register the plugin manifest", ManifestSha256: digest, Manifest: manifest, PluginManifest: &pluginManifest}), http.StatusCreated)
	return digest
}

func (f *licenceTrustFixture) importGrants(grants ...[]byte) PluginEntitlementBundleImport {
	f.t.Helper()
	return f.importBundle(map[string][][]byte{"grants": grants})
}

func (f *licenceTrustFixture) importRevocations(snapshots ...[]byte) PluginEntitlementBundleImport {
	f.t.Helper()
	return f.importBundle(map[string][][]byte{"revocations": snapshots})
}

// importBundle imports a bundle of the grants and revocations of documents.
func (f *licenceTrustFixture) importBundle(documents map[string][][]byte) PluginEntitlementBundleImport {
	f.t.Helper()
	bundle := map[string]any{"schema_version": 1}
	for _, kind := range []string{"grants", "revocations"} {
		encoded := []string{}
		for _, document := range documents[kind] {
			encoded = append(encoded, base64.RawURLEncoding.EncodeToString(document))
		}
		bundle[kind] = encoded
	}
	raw, err := json.Marshal(bundle)
	require.NoError(f.t, err)
	return decode[PluginEntitlementBundleImport](f.t, f.api.call(pluginOperator, http.MethodPost, "/plugin-entitlement-bundles", uuid.NewString(),
		PluginEntitlementBundleImportRequest{ExpectedRevision: f.api.revision(), Reason: "Import the licence", Bundle: raw}), http.StatusOK)
}

// step runs one Plugin Manager command over HTTP.
func (f *licenceTrustFixture) step(method, path string, status int, body any) PluginInstallation {
	f.t.Helper()
	return decode[PluginInstallation](f.t, f.api.call(pluginOperator, method, path, uuid.NewString(), body), status)
}

// state is what the plugin's licence decides for feature-a in acme.
func (f *licenceTrustFixture) state(plugin string) string {
	f.t.Helper()
	_, descriptor, found := f.registry.Installation(f.t.Context(), "acme", plugin)
	require.True(f.t, found)
	return descriptor.Entitlement.Features["feature-a"].State
}

// licence is the operator's read of the installation's licence: its trust
// source and the state of the grant that covers acme.
func (f *licenceTrustFixture) licence(id uuid.UUID) (PluginInstallationEntitlementTrustSource, PluginEntitlementGrantState) {
	f.t.Helper()
	read := decode[PluginInstallation](f.t, f.api.call(pluginOperator, http.MethodGet, "/plugin-installations/"+id.String(), "", nil), http.StatusOK)
	require.NotNil(f.t, read.Entitlement)
	require.Len(f.t, read.Organizations, 1)
	require.NotNil(f.t, read.Organizations[0].EntitlementGrant)
	return read.Entitlement.TrustSource, read.Organizations[0].EntitlementGrant.State
}

// licensedSecond is a second licensed plugin without service actions,
// enabled for acme.
func licensedSecond() plugins.Installation {
	return plugins.Installation{ID: "dev.example.second", DisplayName: "Second", Version: "1.0.0", Backend: "https://second.example.test",
		Organizations: map[string]plugins.AvailabilityState{"acme": plugins.StateAvailable},
		Entitlement:   &plugins.EntitlementDeclaration{Mode: "required", Features: []string{"feature-a"}, Limits: []string{}}}
}

// A package that brings the licence trust of its plugin licenses it without
// an operator trust file: the import, discovery, effects and the operator
// read all use it.
func TestPackageTrustLicensesThePluginWithoutATrustFile(t *testing.T) {
	f := newLicenceTrustFixture(t, nil)
	key := newLicenceKey(t, "workflow-2026")
	item := licensedWorkflow()
	manifest := pluginManifestOf(t, item, trustDocument(t, entitlements.Development, item.ID, key))
	id := f.install(item, manifest)
	f.register(item, manifest)

	imported := f.importGrants(key.grant(t, item.ID, id, f.acme, f.base))
	require.Empty(t, imported.Diagnostics)
	require.Equal(t, 1, imported.ImportedGrants)
	require.Equal(t, "valid", f.state(item.ID))
	served, _, found := f.registry.Installation(t.Context(), "acme", item.ID)
	require.True(t, found)
	tx, err := f.server.pluginEffectDatabase("acme", served, "effect.commit", false).BeginTx(t.Context(), nil)
	require.NoError(t, err)
	require.NoError(t, tx.Rollback())
	source, state := f.licence(id)
	require.Equal(t, PluginInstallationEntitlementTrustSourcePackage, source)
	require.Equal(t, PluginEntitlementGrantStateValid, state)
}

// Plugins may trust different keys under one issuer ID. Each plugin's
// licences verify only against its own package's trust, so one plugin's key
// never licenses another plugin.
func TestOnePluginsPackageTrustNeverLicensesAnother(t *testing.T) {
	f := newLicenceTrustFixture(t, nil)
	workflowKey, secondKey := newLicenceKey(t, "workflow-2026"), newLicenceKey(t, "second-2026")
	workflow, second := licensedWorkflow(), licensedSecond()
	workflowManifest := pluginManifestOf(t, workflow, trustDocument(t, entitlements.Development, workflow.ID, workflowKey))
	secondManifest := pluginManifestOf(t, second, trustDocument(t, entitlements.Development, second.ID, secondKey))
	workflowID, secondID := f.install(workflow, workflowManifest), f.install(second, secondManifest)
	f.register(workflow, workflowManifest)
	f.register(second, secondManifest)

	foreign := f.importGrants(workflowKey.grant(t, second.ID, secondID, f.acme, f.base))
	require.Zero(t, foreign.ImportedGrants, "the workflow plugin's key cannot license the second plugin")
	imported := f.importGrants(workflowKey.grant(t, workflow.ID, workflowID, f.acme, f.base), secondKey.grant(t, second.ID, secondID, f.acme, f.base))
	require.Empty(t, imported.Diagnostics)
	require.Equal(t, 2, imported.ImportedGrants)
	require.Equal(t, "valid", f.state(workflow.ID))
	require.Equal(t, "valid", f.state(second.ID))
}

// The licence trust a package brings replaces the operator's trust file for
// its plugin; the two are never combined. A grant only the file trusts no
// longer verifies once the plugin manifest is registered.
func TestPackageTrustReplacesTheTrustFile(t *testing.T) {
	operatorKey, packageKey := newLicenceKey(t, "operator-2026"), newLicenceKey(t, "package-2026")
	item := licensedWorkflow()
	f := newLicenceTrustFixture(t, trustDocument(t, entitlements.Development, item.ID, operatorKey))
	manifest := pluginManifestOf(t, item, trustDocument(t, entitlements.Development, item.ID, packageKey))
	id := f.install(item, manifest)
	require.Equal(t, 1, f.importGrants(operatorKey.grant(t, item.ID, id, f.acme, f.base)).ImportedGrants)
	require.Equal(t, "valid", f.state(item.ID))
	source, _ := f.licence(id)
	require.Equal(t, PluginInstallationEntitlementTrustSourceOperatorFile, source)

	f.register(item, manifest)
	require.Equal(t, "untrusted", f.state(item.ID))
	source, state := f.licence(id)
	require.Equal(t, PluginInstallationEntitlementTrustSourcePackage, source)
	require.Equal(t, PluginEntitlementGrantStateUntrusted, state)
	require.Zero(t, f.importGrants(operatorKey.issue(t, uuid.New(), 2, item.ID, id, f.acme, f.base)).ImportedGrants, "an import does not combine them either")
}

// A package trust of another class than Core's mode verifies no grant, and
// Core does not fall back to its trust file, even for the same key.
func TestPackageTrustOfAnotherClassVerifiesNoGrant(t *testing.T) {
	key := newLicenceKey(t, "workflow-2026")
	item := licensedWorkflow()
	f := newLicenceTrustFixture(t, trustDocument(t, entitlements.Development, item.ID, key))
	manifest := pluginManifestOf(t, item, trustDocument(t, entitlements.Production, item.ID, key))
	id := f.install(item, manifest)
	require.Equal(t, 1, f.importGrants(key.grant(t, item.ID, id, f.acme, f.base)).ImportedGrants)
	require.Equal(t, "valid", f.state(item.ID))

	f.register(item, manifest)
	require.Equal(t, "untrusted", f.state(item.ID))
	source, state := f.licence(id)
	require.Equal(t, PluginInstallationEntitlementTrustSourcePackage, source)
	require.Equal(t, PluginEntitlementGrantStateUntrusted, state)
}

// An upgrade switches the licence trust together with the package, at
// activation. Until then the trust of the served package decides, so a
// successor that drops a key leaves that key's grants valid until it serves.
func TestUpgradeSwitchesTheLicenceTrustAtActivation(t *testing.T) {
	f := newLicenceTrustFixture(t, nil)
	retired, current := newLicenceKey(t, "workflow-2025"), newLicenceKey(t, "workflow-2026")
	item := licensedWorkflow()
	predecessor := pluginManifestOf(t, item, trustDocument(t, entitlements.Development, item.ID, retired, current))
	id := f.install(item, predecessor)
	f.register(item, predecessor)
	require.Equal(t, 1, f.importGrants(retired.grant(t, item.ID, id, f.acme, f.base)).ImportedGrants)

	successor := item
	successor.Version = "1.1.0"
	digest := f.register(successor, pluginManifestOf(t, successor, trustDocument(t, entitlements.Development, item.ID, current)))
	path := "/plugin-installations/" + id.String()
	decode[PluginInstallation](t, f.api.call(pluginOperator, http.MethodPost, path+"/upgrade", uuid.NewString(),
		PluginInstallationUpgrade{ExpectedRevision: f.api.revision(), Reason: "Upgrade the plugin", PackageSha256: digest}), http.StatusOK)
	require.Equal(t, "valid", f.state(item.ID), "the predecessor's trust decides until the switch")
	_, state := f.licence(id)
	require.Equal(t, PluginEntitlementGrantStateValid, state)

	fleet.serve(t, item.Backend, id, digest)
	decode[PluginInstallation](t, f.api.call(pluginOperator, http.MethodPost, path+"/actions/activate", uuid.NewString(), command(f.api.revision(), "Switch to the successor")), http.StatusOK)
	require.Equal(t, "untrusted", f.state(item.ID))
	_, state = f.licence(id)
	require.Equal(t, PluginEntitlementGrantStateUntrusted, state)
}

// Only a package the running plugin proved at activation brings trust. A
// Plugin Manager writer can register a plugin manifest with a key of his own
// and install it, but while it is never activated the key neither licenses
// nor revokes, so it cannot make the plugin's genuine snapshots stale later.
func TestAnUnprovenPackageBringsNoTrust(t *testing.T) {
	operatorKey, forged, genuine := newLicenceKey(t, "operator-2026"), newLicenceKey(t, "forged"), newLicenceKey(t, "second-2026")
	f := newLicenceTrustFixture(t, trustDocument(t, entitlements.Development, "dev.example.workflow", operatorKey))
	second := licensedSecond()
	forgery := second
	forgery.Version = "9.9.9"
	digest := f.register(forgery, pluginManifestOf(t, forgery, trustDocument(t, entitlements.Development, second.ID, forged)))
	installed := decode[PluginInstallation](t, f.api.call(pluginOperator, http.MethodPost, "/plugin-installations", uuid.NewString(),
		PluginInstallationCreate{ExpectedRevision: f.api.revision(), Reason: "Install the forged package", PackageSha256: digest, BackendUrl: second.Backend}), http.StatusCreated)
	require.Equal(t, PluginInstallationEntitlementTrustSourceOperatorFile, installed.Entitlement.TrustSource)
	require.Zero(t, f.importGrants(forged.grant(t, second.ID, installed.InstallationId, f.acme, f.base)).ImportedGrants)
	require.Zero(t, f.importRevocations(forged.revoke(t, 9, f.base, uuid.New())).ImportedRevocations)
	path := "/plugin-installations/" + installed.InstallationId.String()
	f.step(http.MethodPost, path+"/actions/uninstall", http.StatusOK, command(f.api.revision(), "Uninstall the forged package"))
	f.step(http.MethodDelete, path, http.StatusOK, command(f.api.revision(), "Purge the forged package"))

	manifest := pluginManifestOf(t, second, trustDocument(t, entitlements.Development, second.ID, genuine))
	f.register(second, manifest)
	id := f.install(second, manifest)
	issuance := uuid.New()
	require.Equal(t, 1, f.importGrants(genuine.issue(t, issuance, 1, second.ID, id, f.acme, f.base)).ImportedGrants)
	revoked := f.importRevocations(genuine.revoke(t, 2, f.base, issuance))
	require.Empty(t, revoked.Diagnostics)
	require.Equal(t, 1, revoked.ImportedRevocations)
	require.Equal(t, "revoked", f.state(second.ID))
}

// The package of a started upgrade brings no trust before its activation: a
// snapshot signed by its key is not imported and does not make the served
// package's later genuine snapshot stale.
func TestAnUpgradeTargetBringsNoTrustBeforeActivation(t *testing.T) {
	f := newLicenceTrustFixture(t, nil)
	forged, genuine := newLicenceKey(t, "forged"), newLicenceKey(t, "workflow-2026")
	item := licensedWorkflow()
	manifest := pluginManifestOf(t, item, trustDocument(t, entitlements.Development, item.ID, genuine))
	id := f.install(item, manifest)
	f.register(item, manifest)
	issuance := uuid.New()
	require.Equal(t, 1, f.importGrants(genuine.issue(t, issuance, 1, item.ID, id, f.acme, f.base)).ImportedGrants)
	successor := item
	successor.Version = "1.1.0"
	digest := f.register(successor, pluginManifestOf(t, successor, trustDocument(t, entitlements.Development, item.ID, forged)))
	f.step(http.MethodPost, "/plugin-installations/"+id.String()+"/upgrade", http.StatusOK,
		PluginInstallationUpgrade{ExpectedRevision: f.api.revision(), Reason: "Upgrade the plugin", PackageSha256: digest})

	require.Zero(t, f.importRevocations(forged.revoke(t, 9, f.base, uuid.New())).ImportedRevocations)
	revoked := f.importRevocations(genuine.revoke(t, 2, f.base, issuance))
	require.Empty(t, revoked.Diagnostics)
	require.Equal(t, 1, revoked.ImportedRevocations)
	require.Equal(t, "revoked", f.state(item.ID))
}

// An uninstalled installation may have been uninstalled before it was ever
// activated, and Core does not record which, so its package's trust does not
// count until a reinstall is activated. A snapshot imported meanwhile reaches
// the plugin when it is imported again after the reinstall.
func TestRevocationsWhileUninstalledNeedAnImportAfterTheReinstall(t *testing.T) {
	f := newLicenceTrustFixture(t, nil)
	key := newLicenceKey(t, "second-2026")
	second := licensedSecond()
	manifest := pluginManifestOf(t, second, trustDocument(t, entitlements.Development, second.ID, key))
	id := f.install(second, manifest)
	f.register(second, manifest)
	issuance := uuid.New()
	require.Equal(t, 1, f.importGrants(key.issue(t, issuance, 1, second.ID, id, f.acme, f.base)).ImportedGrants)
	path := "/plugin-installations/" + id.String()
	f.step(http.MethodPost, path+"/actions/uninstall", http.StatusOK, command(f.api.revision(), "Uninstall the plugin"))

	revocation := key.revoke(t, 1, f.base, issuance)
	require.Zero(t, f.importRevocations(revocation).ImportedRevocations)
	f.step(http.MethodPost, path+"/actions/reinstall", http.StatusOK, command(f.api.revision(), "Reinstall the plugin"))
	f.step(http.MethodPost, path+"/actions/activate", http.StatusOK, command(f.api.revision(), "Serve it again"))
	f.step(http.MethodPut, path+"/organizations/acme", http.StatusOK, PluginEnablementPut{ExpectedRevision: f.api.revision(), Reason: "Enable acme again", State: PluginEnablementPutStateEnabled})
	require.Equal(t, "valid", f.state(second.ID), "the snapshot imported while uninstalled did not reach the plugin")
	require.Equal(t, 1, f.importRevocations(revocation).ImportedRevocations)
	require.Equal(t, "revoked", f.state(second.ID))
}

// Plugins may share an issuer ID, and grants are stored per issuer and
// issuance ID. Issuance IDs are random, so another plugin's issuer cannot
// take one in advance; one copied from a grant already imported is refused
// as that document alone, and the grant it copies keeps applying.
func TestAGrantReusingAnotherPluginsIssuanceIDIsSkipped(t *testing.T) {
	f := newLicenceTrustFixture(t, nil)
	workflowKey, secondKey := newLicenceKey(t, "workflow-2026"), newLicenceKey(t, "second-2026")
	workflow, second := licensedWorkflow(), licensedSecond()
	workflowManifest := pluginManifestOf(t, workflow, trustDocument(t, entitlements.Development, workflow.ID, workflowKey))
	secondManifest := pluginManifestOf(t, second, trustDocument(t, entitlements.Development, second.ID, secondKey))
	workflowID, secondID := f.install(workflow, workflowManifest), f.install(second, secondManifest)
	f.register(workflow, workflowManifest)
	f.register(second, secondManifest)
	issuance := uuid.New()
	require.Equal(t, 1, f.importGrants(workflowKey.issue(t, issuance, 1, workflow.ID, workflowID, f.acme, f.base)).ImportedGrants)

	imported := f.importGrants(secondKey.issue(t, issuance, 1, second.ID, secondID, f.acme, f.base), workflowKey.issue(t, uuid.New(), 2, workflow.ID, workflowID, f.acme, f.base))
	require.Equal(t, 1, imported.ImportedGrants, "the workflow plugin's renewal in the same bundle is imported")
	require.Len(t, imported.Diagnostics, 1)
	require.Equal(t, pluginentitlements.DiagnosticGrantRejected, imported.Diagnostics[0].Code)
	require.Contains(t, imported.Diagnostics[0].Detail, "already holds the issuance ID")
	require.Equal(t, "valid", f.state(workflow.ID))
	require.Equal(t, "not_entitled", f.state(second.ID))
}

// A partner plugin may reuse the issuer ID of the operator file with a key of
// its own. A snapshot of the file's issuer verifies only for the plugins that
// issuer is trusted for, so one imported while the partner still uses the
// file, before its package is proven, does not make the partner's own
// snapshots stale once its package trust counts. Registration, installation
// and activation run through the operator API.
func TestOperatorFileSnapshotsDoNotFreezeAPartnersRevocations(t *testing.T) {
	operatorKey, partnerKey := newLicenceKey(t, "operator-2026"), newLicenceKey(t, "partner-2026")
	workflow, partner := licensedWorkflow(), licensedSecond()
	f := newLicenceTrustFixture(t, trustDocument(t, entitlements.Development, workflow.ID, operatorKey))
	installPlugin(t, f.db, workflow)
	digest := f.register(partner, pluginManifestOf(t, partner, trustDocument(t, entitlements.Development, partner.ID, partnerKey)))
	installation := decode[PluginInstallation](t, f.api.call(pluginOperator, http.MethodPost, "/plugin-installations", uuid.NewString(),
		PluginInstallationCreate{ExpectedRevision: f.api.revision(), Reason: "Install the partner plugin", PackageSha256: digest, BackendUrl: partner.Backend}), http.StatusCreated)
	require.Equal(t, 1, f.importRevocations(operatorKey.revoke(t, 40, f.base, uuid.New())).ImportedRevocations, "the operator file's plugin takes the snapshot")

	path := "/plugin-installations/" + installation.InstallationId.String()
	fleet.serve(t, partner.Backend, installation.InstallationId, digest)
	f.step(http.MethodPost, path+"/actions/activate", http.StatusOK, command(f.api.revision(), "Activate the partner plugin"))
	f.step(http.MethodPut, path+"/organizations/acme", http.StatusOK, PluginEnablementPut{ExpectedRevision: f.api.revision(), Reason: "Enable acme", State: PluginEnablementPutStateEnabled})
	issuance := uuid.New()
	require.Equal(t, 1, f.importGrants(partnerKey.issue(t, issuance, 1, partner.ID, installation.InstallationId, f.acme, f.base)).ImportedGrants)
	revoked := f.importRevocations(partnerKey.revoke(t, 3, f.base, issuance))
	require.Empty(t, revoked.Diagnostics)
	require.Equal(t, 1, revoked.ImportedRevocations)
	require.Equal(t, "revoked", f.state(partner.ID))
}

// A stored package trust that no longer parses, for example after the trust
// schema became stricter, degrades only its own plugin: a bundle import still
// imports the other plugins' documents and reports the trust, and the
// operator read still answers. The manifest here trusts an issuer for two
// plugins, which registration refuses today, so it is stored directly; its
// digest still satisfies the database check.
func TestAPackageTrustThatNoLongerParsesDegradesOnlyItsPlugin(t *testing.T) {
	f := newLicenceTrustFixture(t, nil)
	key := newLicenceKey(t, "workflow-2026")
	workflow, broken := licensedWorkflow(), licensedSecond()
	workflowManifest := pluginManifestOf(t, workflow, trustDocument(t, entitlements.Development, workflow.ID, key))
	workflowID := f.install(workflow, workflowManifest)
	f.register(workflow, workflowManifest)
	trust := trustDocument(t, entitlements.Development, broken.ID, key)
	trust["issuers"].([]any)[0].(map[string]any)["plugin_ids"] = []string{broken.ID, workflow.ID}
	brokenManifest := pluginManifestOf(t, broken, trust)
	brokenID := f.install(broken, brokenManifest)
	tx, err := f.db.BeginTx(t.Context(), nil)
	require.NoError(t, err)
	require.NoError(t, model.AttachPluginManifest(t.Context(), tx, sha256Hex(brokenManifest), brokenManifest))
	require.NoError(t, tx.Commit())

	imported := f.importGrants(key.grant(t, workflow.ID, workflowID, f.acme, f.base))
	require.Equal(t, 1, imported.ImportedGrants)
	require.Len(t, imported.Diagnostics, 1)
	require.Equal(t, pluginentitlements.DiagnosticTrustRejected, imported.Diagnostics[0].Code)
	require.Contains(t, imported.Diagnostics[0].Detail, "the licence trust of plugin dev.example.second was not applied")
	read := decode[PluginInstallation](t, f.api.call(pluginOperator, http.MethodGet, "/plugin-installations/"+brokenID.String(), "", nil), http.StatusOK)
	require.Equal(t, PluginInstallationEntitlementTrustSourcePackage, read.Entitlement.TrustSource)
	require.Len(t, decode[PluginInstallationPage](t, f.api.call(pluginOperator, http.MethodGet, "/plugin-installations", "", nil), http.StatusOK).Items, 2)
}

// A disabled installation still serves the package the running plugin
// proved, so its trust keeps deciding: the operator read and discovery show
// the grant valid, and safety work, which a disabled installation keeps,
// proceeds under the feature the grant activated.
func TestADisabledInstallationKeepsItsPackageTrust(t *testing.T) {
	f := newLicenceTrustFixture(t, nil)
	key := newLicenceKey(t, "workflow-2026")
	item := licensedWorkflow()
	manifest := pluginManifestOf(t, item, trustDocument(t, entitlements.Development, item.ID, key))
	id := f.install(item, manifest)
	f.register(item, manifest)
	require.Equal(t, 1, f.importGrants(key.grant(t, item.ID, id, f.acme, f.base)).ImportedGrants)
	effect := func(safety bool) {
		t.Helper()
		served, _, found := f.registry.Installation(t.Context(), "acme", item.ID)
		require.True(t, found)
		tx, err := f.server.pluginEffectDatabase("acme", served, "effect.commit", safety).BeginTx(t.Context(), nil)
		require.NoError(t, err)
		require.NoError(t, tx.Commit())
	}
	effect(false)

	f.step(http.MethodPost, "/plugin-installations/"+id.String()+"/actions/disable", http.StatusOK, command(f.api.revision(), "Pause the plugin"))
	source, state := f.licence(id)
	require.Equal(t, PluginInstallationEntitlementTrustSourcePackage, source)
	require.Equal(t, PluginEntitlementGrantStateValid, state)
	require.Equal(t, "valid", f.state(item.ID))
	effect(true)
}

// A bundle is refused for lack of trust only while neither the operator file
// nor a proven package brings any: an unproven package's trust does not
// count, the same trust counts once the plugin proved the package.
func TestTheNoTrustRefusalCountsOnlyProvenPackageTrust(t *testing.T) {
	f := newLicenceTrustFixture(t, nil)
	key := newLicenceKey(t, "second-2026")
	item := licensedSecond()
	digest := f.register(item, pluginManifestOf(t, item, trustDocument(t, entitlements.Development, item.ID, key)))
	installation := decode[PluginInstallation](t, f.api.call(pluginOperator, http.MethodPost, "/plugin-installations", uuid.NewString(),
		PluginInstallationCreate{ExpectedRevision: f.api.revision(), Reason: "Install the plugin", PackageSha256: digest, BackendUrl: item.Backend}), http.StatusCreated)
	refused := f.importGrants(key.grant(t, item.ID, installation.InstallationId, f.acme, f.base))
	require.Len(t, refused.Diagnostics, 1)
	require.Equal(t, pluginentitlements.DiagnosticBundleRejected, refused.Diagnostics[0].Code)
	require.Equal(t, "the bundle was not imported because no issuer trust is configured", refused.Diagnostics[0].Detail)

	path := "/plugin-installations/" + installation.InstallationId.String()
	fleet.serve(t, item.Backend, installation.InstallationId, digest)
	f.step(http.MethodPost, path+"/actions/activate", http.StatusOK, command(f.api.revision(), "Activate the plugin"))
	f.step(http.MethodPut, path+"/organizations/acme", http.StatusOK, PluginEnablementPut{ExpectedRevision: f.api.revision(), Reason: "Enable acme", State: PluginEnablementPutStateEnabled})
	imported := f.importGrants(key.grant(t, item.ID, installation.InstallationId, f.acme, f.base))
	require.Empty(t, imported.Diagnostics)
	require.Equal(t, 1, imported.ImportedGrants)
}
