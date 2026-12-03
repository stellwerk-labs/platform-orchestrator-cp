# ADR: plugin package trust

Status: plugin contract level `v1alpha` for first-party plugins.
Date: 2026-10-08.

## Context

A plugin reaches a cluster as a signed OCI package: a strict plugin manifest,
one static executable per platform and optional UI assets, released together
with a detached signature and signed SBOM and provenance attestations. Two
components handle it:

- The plugin runtime pulls the package, verifies it and runs the executable
  as its own workload.
- Core's Plugin Manager records the package (the SHA-256 of the plugin
  manifest and the registration manifest Core serves for it), activates the
  installation, routes to it and authorizes every effect the plugin asks for.

Signature checks could live in either or in both. This decision says which,
and what Core relies on instead.

## What is checked where

The plugin runtime, in each Pod's init containers and before every start:

| Step | Check |
|---|---|
| `verify-envelope` | The fetched OCI manifest is the package digest the operator pinned and names the plugin manifest hash the operator approved; only layers of the package format are admitted. Nothing else is pulled before this passes. |
| `verify-publisher` | The operator's trust bootstrap (`publishers.json`, never taken from a package) pins the publisher of the plugin ID and its keys. The package signature and the SBOM and provenance attestations are verified offline as one release set against a pinned, unrevoked key; Cosign verifies each part again. |
| `validate` | The plugin manifest, the executable for the platform and the UI assets match their digests; a read-only receipt records the result. |
| `run` | Package and receipt are verified again, the executable is read once, checked, sealed in memory and executed from there, so nothing written to the package volume later changes what runs. The plugin receives `STELLWERK_PACKAGE_SHA256`, the digest of the plugin manifest this verification accepted, and nothing it could inherit instead. |

Core:

| Step | Check |
|---|---|
| Register a package | An operator holding `plugin_manager_write` records the plugin manifest digest with the registration manifest; the same digest never names another manifest. The operator may register the plugin manifest itself; Core then requires its SHA-256 to be the digest and its plugin, version and entitlement declaration to match the registration manifest. |
| Activate | Core reads the running plugin's status and serves the registrations only while it reports exactly the installation UUID, the package digest and the migration generation Core recorded (`plugin_package_digest_mismatch` and the other diagnostics otherwise). An upgrade switches only when the plugin reports the target digest. |
| Every effect | The effect re-verifies, in its own transaction, that the installation UUID and package digest it was authorized for are still the served ones. Licence grants bind to the installation UUID Core assigned. |

## Decision

Only the plugin runtime verifies package signatures. Core holds no publisher
trust and verifies no package signature. It binds activation, upgrade and
every effect to the package digest that the running plugin reports, which
the runtime derived from its own verification.

Reasons:

- Verification belongs where the bytes run. The runtime checks the package it
  executes, from the bytes it executes; a check in Core would cover a copy
  Core never runs, at another time.
- A second verifier in Core needs a second trust bootstrap (publishers, keys,
  validity windows, revocations) that operators keep in step with the
  runtime's. For first-party plugins it adds no check that the digest binding
  does not already give.
- The runtime verifies offline, so air-gapped installations need nothing from
  Core for package trust.
- Core never executes plugin code. Package trust and licence trust stay
  separate: Core verifies signed licence grants offline with its own issuer
  trust ([plugin-entitlements.md](plugin-entitlements.md)).

## Amendment, 2026-12-02: licence trust from the package

A package may bring the licence trust of its own plugin in its plugin
manifest (`entitlement.trust`). Core reads it from the plugin manifest the
operator registers and binds those bytes to the package through their
SHA-256, the digest the running plugin proves at activation, and uses the
trust only after that proof, while the installation is active or disabled.
Core still holds no publisher trust and verifies no package signature: the
trust is the signed package's own because the runtime verified the package
with that digest, or because the cluster operator built the image, the same
actor who can replace the operator's trust file. A Plugin Manager writer can
register a plugin manifest of his own, but no running plugin proves its
digest, under the limits below.

Core refuses trust whose issuers name another plugin or several, keeps
revocation state per plugin and uses the trust of the served package only, so
one package's trust never licenses or revokes another plugin. When a package
registers its plugin manifest, Core also refuses a registration manifest that
drops its entitlement declaration. Packages registered without it keep the
operator's trust file ([plugin-entitlements.md](plugin-entitlements.md)).

## What the activation proof establishes

The proof is a plain HTTPS GET of the plugin status path at the backend
origin of the installation. It establishes that whatever answers at that
origin, with a certificate Core trusts for plugin backends, reports the
installation UUID and the package digest. It does not establish that the
plugin runtime verified that package:

- A Plugin Manager writer chooses the backend origin when he creates an
  installation.
- Core trusts certificates of plugin backends as follows (built 2026-12-03,
  for status reads, operation calls and maintenance reads alike). With a
  plugin CA configured (`PLUGIN_CA_FILE`), it trusts only that CA bundle.
  Without one, it trusts the platform's system roots. With the plugin host
  off, Core reads no plugin CA, activates nothing and calls no plugin; only
  the maintenance status still reads plugin backends, with the platform
  roots.

So a writer who can stand up an HTTPS endpoint that answers the status path
with a certificate Core trusts can forge the proof. He purges the genuine
installation, which needs its safety work settled, registers a package with a
plugin manifest that brings his own key, creates an installation with his
origin and activates it. His key then licenses the plugin ID and writes its
revocation state. What this gains inside a plugin depends on whether the
plugin pins the installation UUID in the requests Core signs for it.

Who can obtain such a certificate:

- Without a plugin CA, anyone with a certificate from a public CA. The
  forgery stays open on installations that configure none.
- With a plugin CA, anyone the plugin CA issues certificates to, and anyone
  who runs a backend that already holds one, which is every plugin backend.
  Through a cert-manager ClusterIssuer, anyone who may create a `Certificate`
  or `CertificateRequest` in any namespace gets a certificate for any name.
  The plugin CA must issue only for plugin backends, its key and its issuance
  must be restricted (a namespaced Issuer or an approval policy), and it must
  never be a public or widely used corporate CA.
- With `PLUGIN_DEVELOPMENT_HTTP`, backends may use plain HTTP and nothing is
  verified.

Core reads the proof only at activation and upgrade. An installation
activated while Core still trusted the platform roots next to the plugin CA
is not proven again; if its backend is refused after the upgrade, it was
proven under the wider trust and needs to be checked. Core checks no
certificate revocation: a plugin CA whose key leaked stays trusted until it
leaves the bundle and Core restarts.

Open mitigation, not built:

- An operator allowlist of backend origins that Plugin Manager writers cannot
  change.

## Known properties

- Core and the plugin runtime parse the plugin manifest with the same Go
  decoder, `encoding/json`: keys match case-insensitively and the last of
  duplicate keys wins. The trust document itself refuses duplicate keys.
  Rejecting duplicates in the whole plugin manifest would be defence in depth.

## What the binding guarantees

- Core serves a registration manifest only while the running plugin reports
  the digest the operator registered it under. A runtime that started another
  package, or an unverified one, reports another digest and is refused.
- A package registered under a digest never changes; an upgrade is a new
  digest, served only once the runtime reports it.

It does not guarantee:

- That the registration manifest belongs to the package. Core trusts the
  operator holding `plugin_manager_write` to register the registration
  manifest that ships with the package digest; a registered plugin manifest
  only pins its plugin, version and entitlement mode, features and limits.
  Which operation or service action requires which feature still comes from
  the registration manifest alone, so a writer can map a licensed operation
  to the cheapest declared feature.
- Anything about a runtime that lies. The runtime, its init containers and
  its trust bootstrap are part of the trusted base of an installation, like
  Core's own image.
- Verification in development. The runtime's `development-untrusted` policy
  skips signature verification and tells the plugin so; production licence
  trust refuses development material.

## Consequences

- Operators configure publisher trust once, in the plugin runtime chart, and
  rotate or revoke keys there; restarting the runtime applies a change.
- Partner publishers and packages from outside the operator's control need
  more than operator trust for the registration manifest: a registration
  manifest inside the signed package, verified by Core against publisher
  trust, would close that gap. Revisit this decision before the plugin
  contract leaves `v1alpha` for partners.
