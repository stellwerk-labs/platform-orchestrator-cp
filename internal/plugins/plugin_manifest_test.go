package plugins

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// rolloutsPluginManifest is a plugin manifest of dev.example.rollouts 1.2.0
// that requires the feature rollouts and brings production trust for itself.
func rolloutsPluginManifest(t *testing.T) map[string]any {
	t.Helper()
	public, _, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	der, err := x509.MarshalPKIXPublicKey(public)
	require.NoError(t, err)
	return map[string]any{
		"schemaVersion": 1, "pluginId": "dev.example.rollouts", "pluginVersion": "1.2.0", "runtimeProfile": "native-static-v1", "protocolVersion": 1,
		"executables": map[string]any{"linux/amd64": map[string]string{"path": "bin/linux/amd64/plugin", "sha256": strings.Repeat("a", 64)}},
		"entitlement": map[string]any{"mode": "required", "features": []string{"rollouts"}, "limits": []string{}, "trust": map[string]any{
			"schema_version": 1, "trust_class": "production", "issuers": []any{map[string]any{
				"id": "stellwerk", "plugin_ids": []string{"dev.example.rollouts"},
				"keys": []any{map[string]any{"kid": "c3RlbGx3ZXJrLTIwMjY", "public_key_pem": string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})),
					"purposes": []string{"grant", "revocation"}, "valid_from": 0, "valid_until": 0}},
			}},
		}},
	}
}

func sha256Hex(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// Each case breaks exactly one rule a registered plugin manifest must
// keep; the error names the rule.
func TestPluginManifestRefusals(t *testing.T) {
	registration := Manifest{ID: "dev.example.rollouts", Version: "1.2.0", Entitlement: &EntitlementDeclaration{Mode: EntitlementRequired, Features: []string{"rollouts"}, Limits: []string{}}}
	encode := func(manifest map[string]any) []byte {
		raw, err := json.Marshal(manifest)
		require.NoError(t, err)
		return raw
	}
	valid := encode(rolloutsPluginManifest(t))
	require.NoError(t, ValidatePluginManifest(valid, sha256Hex(valid), registration))

	entitlement := func(manifest map[string]any) map[string]any { return manifest["entitlement"].(map[string]any) }
	issuer := func(manifest map[string]any) map[string]any {
		return entitlement(manifest)["trust"].(map[string]any)["issuers"].([]any)[0].(map[string]any)
	}
	for name, test := range map[string]struct {
		change       func(manifest map[string]any)
		digest       func(raw []byte) string
		registration func(*Manifest)
		refusal      string
	}{
		"another digest": {
			change:  func(map[string]any) {},
			digest:  func(raw []byte) string { return sha256Hex(append(slices.Clone(raw), '\n')) },
			refusal: "the SHA-256 of the plugin manifest is not the manifest digest",
		},
		"larger than the runtime accepts": {
			change:  func(manifest map[string]any) { manifest["padding"] = strings.Repeat("x", MaxPluginManifestBytes) },
			refusal: "the plugin manifest exceeds 262144 bytes",
		},
		"another schema version": {
			change:  func(manifest map[string]any) { manifest["schemaVersion"] = 2 },
			refusal: "the plugin manifest has schema version 2",
		},
		"another plugin": {
			change:  func(manifest map[string]any) { manifest["pluginId"] = "dev.example.drift" },
			refusal: "the plugin manifest is plugin dev.example.drift version 1.2.0",
		},
		"another version": {
			change:  func(manifest map[string]any) { manifest["pluginVersion"] = "1.3.0" },
			refusal: "the plugin manifest is plugin dev.example.rollouts version 1.3.0",
		},
		"a registration without the licence requirement": {
			change:       func(map[string]any) {},
			registration: func(m *Manifest) { m.Entitlement = nil },
			refusal:      "another entitlement mode, features or limits",
		},
		"another entitlement mode": {
			change: func(manifest map[string]any) {
				manifest["entitlement"] = map[string]any{"mode": "none", "features": []string{"rollouts"}, "limits": []string{}}
			},
			refusal: "another entitlement mode, features or limits",
		},
		"other features": {
			change:  func(manifest map[string]any) { entitlement(manifest)["features"] = []string{"canary", "rollouts"} },
			refusal: "another entitlement mode, features or limits",
		},
		"other limits": {
			change:  func(manifest map[string]any) { entitlement(manifest)["limits"] = []string{"organizations"} },
			refusal: "another entitlement mode, features or limits",
		},
		"trust without a licence requirement": {
			change: func(manifest map[string]any) {
				trust := entitlement(manifest)["trust"]
				manifest["entitlement"] = map[string]any{"mode": "none", "features": []string{}, "limits": []string{}, "trust": trust}
			},
			registration: func(m *Manifest) {
				m.Entitlement = &EntitlementDeclaration{Mode: "none", Features: []string{}, Limits: []string{}}
			},
			refusal: "only a package whose entitlement mode is required brings licence trust",
		},
		"trust that is no valid trust document": {
			change:  func(manifest map[string]any) { issuer(manifest)["comment"] = "not in the trust schema" },
			refusal: "licence trust: trust JSON object has missing or unknown fields",
		},
		"trust in an issuer of another plugin": {
			change:  func(manifest map[string]any) { issuer(manifest)["plugin_ids"] = []string{"dev.example.drift"} },
			refusal: "licence trust issuer stellwerk must name exactly the plugin dev.example.rollouts",
		},
		"trust in an issuer of several plugins": {
			change: func(manifest map[string]any) {
				issuer(manifest)["plugin_ids"] = []string{"dev.example.rollouts", "dev.example.drift"}
			},
			refusal: "licence trust issuer stellwerk must name exactly the plugin dev.example.rollouts",
		},
	} {
		t.Run(name, func(t *testing.T) {
			manifest := rolloutsPluginManifest(t)
			test.change(manifest)
			raw := encode(manifest)
			digest := sha256Hex(raw)
			if test.digest != nil {
				digest = test.digest(raw)
			}
			expected := registration
			if test.registration != nil {
				test.registration(&expected)
			}
			require.ErrorContains(t, ValidatePluginManifest(raw, digest, expected), test.refusal)
		})
	}
}
