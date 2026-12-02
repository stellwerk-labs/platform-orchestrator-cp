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
	issuance := uuid.New()
	return k.sign(t, map[uint64]any{1: uint64(1), 2: "grant", 3: "development.example", 4: issuance[:], 5: uint64(1), 6: plugin, 7: installation[:], 8: organization[:],
		9: []string{"feature-a"}, 10: map[string]uint64{}, 11: uint64(base - 10), 12: uint64(base - 5), 13: uint64(base + 3600), 14: uint64(base + 7200), 15: "development"})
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

// packageManifestOf is the package manifest of item's release that brings
// trust for its plugin.
func packageManifestOf(t *testing.T, item plugins.Installation, trust map[string]any) []byte {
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
// package manifest, registered without the manifest as an older octl does.
func (f *licenceTrustFixture) install(item plugins.Installation, packageManifest []byte) uuid.UUID {
	f.t.Helper()
	item.ManifestSHA256 = sha256Hex(packageManifest)
	installed := installPlugin(f.t, f.db, item)
	require.NoError(f.t, f.manager.Refresh(f.t.Context()))
	return uuid.MustParse(installed.InstallationID)
}

// register pushes item's package with its package manifest. For a package
// registered without it, this attaches it.
func (f *licenceTrustFixture) register(item plugins.Installation, packageManifest []byte) string {
	f.t.Helper()
	manifest, err := json.Marshal(item.Manifest())
	require.NoError(f.t, err)
	digest := sha256Hex(packageManifest)
	decode[PluginPackage](f.t, f.api.call(pluginOperator, http.MethodPost, "/plugin-packages", uuid.NewString(), PluginPackagePush{
		ExpectedRevision: f.api.revision(), Reason: "Register the package manifest", ManifestSha256: digest, Manifest: manifest, PluginManifest: &packageManifest}), http.StatusCreated)
	return digest
}

func (f *licenceTrustFixture) importGrants(grants ...[]byte) PluginEntitlementBundleImport {
	f.t.Helper()
	encoded := []string{}
	for _, grant := range grants {
		encoded = append(encoded, base64.RawURLEncoding.EncodeToString(grant))
	}
	bundle, err := json.Marshal(map[string]any{"schema_version": 1, "grants": encoded, "revocations": []string{}})
	require.NoError(f.t, err)
	return decode[PluginEntitlementBundleImport](f.t, f.api.call(pluginOperator, http.MethodPost, "/plugin-entitlement-bundles", uuid.NewString(),
		PluginEntitlementBundleImportRequest{ExpectedRevision: f.api.revision(), Reason: "Import the licence", Bundle: bundle}), http.StatusOK)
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

// A package that brings the licence trust of its plugin licenses it without
// an operator trust file: the import, discovery, effects and the operator
// read all use it.
func TestPackageTrustLicensesThePluginWithoutATrustFile(t *testing.T) {
	f := newLicenceTrustFixture(t, nil)
	key := newLicenceKey(t, "workflow-2026")
	item := licensedWorkflow()
	manifest := packageManifestOf(t, item, trustDocument(t, entitlements.Development, item.ID, key))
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
	workflow := licensedWorkflow()
	second := plugins.Installation{ID: "dev.example.second", DisplayName: "Second", Version: "1.0.0", Backend: "https://second.example.test",
		Organizations: map[string]plugins.AvailabilityState{"acme": plugins.StateAvailable},
		Entitlement:   &plugins.EntitlementDeclaration{Mode: "required", Features: []string{"feature-a"}, Limits: []string{}}}
	workflowManifest := packageManifestOf(t, workflow, trustDocument(t, entitlements.Development, workflow.ID, workflowKey))
	secondManifest := packageManifestOf(t, second, trustDocument(t, entitlements.Development, second.ID, secondKey))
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
// longer verifies once the package manifest is registered.
func TestPackageTrustReplacesTheTrustFile(t *testing.T) {
	operatorKey, packageKey := newLicenceKey(t, "operator-2026"), newLicenceKey(t, "package-2026")
	item := licensedWorkflow()
	f := newLicenceTrustFixture(t, trustDocument(t, entitlements.Development, item.ID, operatorKey))
	manifest := packageManifestOf(t, item, trustDocument(t, entitlements.Development, item.ID, packageKey))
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
}

// A package trust of another class than Core's mode verifies no grant, and
// Core does not fall back to its trust file, even for the same key.
func TestPackageTrustOfAnotherClassVerifiesNoGrant(t *testing.T) {
	key := newLicenceKey(t, "workflow-2026")
	item := licensedWorkflow()
	f := newLicenceTrustFixture(t, trustDocument(t, entitlements.Development, item.ID, key))
	manifest := packageManifestOf(t, item, trustDocument(t, entitlements.Production, item.ID, key))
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
	predecessor := packageManifestOf(t, item, trustDocument(t, entitlements.Development, item.ID, retired, current))
	id := f.install(item, predecessor)
	f.register(item, predecessor)
	require.Equal(t, 1, f.importGrants(retired.grant(t, item.ID, id, f.acme, f.base)).ImportedGrants)

	successor := item
	successor.Version = "1.1.0"
	digest := f.register(successor, packageManifestOf(t, successor, trustDocument(t, entitlements.Development, item.ID, current)))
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
