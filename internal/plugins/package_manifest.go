package plugins

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/stellwerk-labs/platform-orchestrator-cp/internal/entitlements"
)

// MaxPackageManifestBytes bounds a package manifest, as the plugin runtime
// does.
const MaxPackageManifestBytes = 256 << 10

// packageManifest is what Core reads of the package manifest
// (plugin-manifest.json): the file whose SHA-256 is the package digest, which
// the plugin runtime verifies and the running plugin proves at activation.
// The runtime owns the rest of its schema.
type packageManifest struct {
	SchemaVersion int                 `json:"schemaVersion"`
	PluginID      string              `json:"pluginId"`
	PluginVersion string              `json:"pluginVersion"`
	Entitlement   *packageEntitlement `json:"entitlement"`
}

// packageEntitlement is the entitlement declaration of a package manifest. A
// package that requires a licence may bring the licence trust of its plugin.
type packageEntitlement struct {
	EntitlementDeclaration
	Trust json.RawMessage `json:"trust"`
}

// ValidatePackageManifest checks the package manifest registered with a
// package: its SHA-256 is the package digest, it names the plugin and version
// of the registration manifest and declares the same entitlement, so a
// registration cannot drop a licence requirement the signed package states,
// and any licence trust it brings is valid and trusts issuers for this plugin
// only.
func ValidatePackageManifest(raw []byte, digest string, registration Manifest) error {
	if len(raw) > MaxPackageManifestBytes {
		return fmt.Errorf("the package manifest exceeds %d bytes", MaxPackageManifestBytes)
	}
	if sum := sha256.Sum256(raw); hex.EncodeToString(sum[:]) != digest {
		return fmt.Errorf("the SHA-256 of the package manifest is not the manifest digest")
	}
	manifest, err := decodePackageManifest(raw)
	if err != nil {
		return err
	}
	if manifest.SchemaVersion != 1 {
		return fmt.Errorf("the package manifest has schema version %d, not 1", manifest.SchemaVersion)
	}
	if manifest.PluginID != registration.ID || manifest.PluginVersion != registration.Version {
		return fmt.Errorf("the package manifest is plugin %s version %s, the registration manifest plugin %s version %s",
			manifest.PluginID, manifest.PluginVersion, registration.ID, registration.Version)
	}
	if !sameEntitlement(manifest.Entitlement, registration.Entitlement) {
		return fmt.Errorf("the package manifest declares another entitlement mode, features or limits than the registration manifest")
	}
	_, err = manifest.licenceTrust()
	return err
}

// LicenceTrust returns the licence trust a registered package manifest
// brings, nil without a package manifest or without trust in it.
func LicenceTrust(raw []byte) (*entitlements.TrustStore, error) {
	if raw == nil {
		return nil, nil
	}
	manifest, err := decodePackageManifest(raw)
	if err != nil {
		return nil, err
	}
	return manifest.licenceTrust()
}

func decodePackageManifest(raw []byte) (packageManifest, error) {
	var manifest packageManifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return packageManifest{}, fmt.Errorf("decode package manifest: %w", err)
	}
	return manifest, nil
}

func sameEntitlement(declared *packageEntitlement, registered *EntitlementDeclaration) bool {
	if declared == nil || registered == nil {
		return declared == nil && registered == nil
	}
	return declared.Mode == registered.Mode && slices.Equal(declared.Features, registered.Features) && slices.Equal(declared.Limits, registered.Limits)
}

// licenceTrust parses the licence trust the manifest brings, nil without one.
// It is a trust document of the class it states; Core's mode decides later
// whether that class is usable. Every issuer must name exactly this plugin,
// so a package never brings trust for another plugin.
func (m packageManifest) licenceTrust() (*entitlements.TrustStore, error) {
	if m.Entitlement == nil || m.Entitlement.Trust == nil {
		return nil, nil
	}
	if m.Entitlement.Mode != EntitlementRequired {
		return nil, fmt.Errorf("only a package whose entitlement mode is required brings licence trust")
	}
	var stated struct {
		TrustClass entitlements.TrustClass `json:"trust_class"`
	}
	if err := json.Unmarshal(m.Entitlement.Trust, &stated); err != nil {
		return nil, fmt.Errorf("licence trust: %w", err)
	}
	trust, err := entitlements.ParseTrustJSON(m.Entitlement.Trust, stated.TrustClass)
	if err != nil {
		return nil, fmt.Errorf("licence trust: %w", err)
	}
	for _, issuer := range trust.Issuers {
		if !slices.Equal(issuer.PluginIDs, []string{m.PluginID}) {
			return nil, fmt.Errorf("licence trust issuer %s must name exactly the plugin %s", issuer.ID, m.PluginID)
		}
	}
	return &trust, nil
}
