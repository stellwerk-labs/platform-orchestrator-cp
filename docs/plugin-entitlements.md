# Plugin entitlements: availability, grace and start-up

Core verifies offline signed licences (COSE_Sign1 grants) for plugins whose
package declares `entitlement.mode: required`. This page describes what each
licence state allows, how clients see the grace warning, and which operator
input can stop Core at start-up. For development licences see
[development-entitlement-tool.md](development-entitlement-tool.md).

## Configuration

| Variable | Meaning |
|---|---|
| `PLUGIN_ENTITLEMENT_MODE` | `production` (default) or `development`. Selects which trust class Core accepts. |
| `PLUGIN_ENTITLEMENT_TRUST_FILE` | Pinned issuer public keys (strict JSON, regular file, no symlink) for plugins whose package brings no licence trust. |

Platform operators import signed grants and revocation snapshots with
`POST /plugin-entitlement-bundles` (platform permission `plugin_manager_write`,
see [adr-plugin-manager.md](adr-plugin-manager.md)). The request carries the
exact bundle file bytes, base64-encoded. An import applies without a restart
and reports how many documents it imported, with one diagnostic per skipped
document. An organization grant matches only the binding (installation UUID,
plugin, organization) of an installation enabled for that organization; an
installation-wide grant matches the installation UUID and plugin of an
installed, active or disabled installation, also before any organization is
enabled. Upgrade, disable, uninstall and reinstall keep the installation UUID,
so imported grants keep applying once the installation serves the
organization again; a purge retires the UUID and its grants never match
again.

## Licence trust

Core verifies a plugin's licences against exactly one trust document:

- The trust its package brings. A package that requires a licence may embed
  the trust of its own plugin in its plugin manifest (`plugin-manifest.json`,
  the signed file whose SHA-256 is the package digest) as
  `entitlement.trust`, a JSON object in the format of the trust file.
  `"trust": null` is refused, not read as absent: a package without trust
  omits the field.
- Otherwise the trust file.

The two are never combined: a package's trust replaces the file for its
plugin, so a grant that only the file trusts shows `untrusted`. A package
trust of another class than `PLUGIN_ENTITLEMENT_MODE` verifies no grant, and
Core does not fall back to the file.

An operator registers the plugin manifest with `POST /plugin-packages`
(`plugin_manifest`: the exact bytes, base64-encoded), next to the registration
manifest (`manifest`). Its SHA-256 must be the package digest, which the
running plugin proves at activation, so the trust is the signed package's own;
Core holds no publisher trust
([adr-plugin-package-trust.md](adr-plugin-package-trust.md)). Core refuses it
when the digest differs or it is larger than 256 KiB, when it is not
`schemaVersion` 1 or names another plugin or version than the registration
manifest, when its entitlement `mode`, `features` or `limits` differ from the
registration manifest's, and when its trust is given without
`mode: required`, is not a valid trust document of its stated class, or has
an issuer whose `plugin_ids` is not exactly the package's plugin.

Pushing a registered digest again with its plugin manifest attaches it to a
package registered without one; a package without one keeps the trust file.
Once a package of a plugin is registered with its plugin manifest, a new
package of that plugin needs one too: without it the next version would fall
back to the trust file, which may still trust a key the publisher dropped.
Core keeps the bytes write-only; package reads and the audit show only
`has_plugin_manifest`. A push body is limited to 2 MiB, and `plugin_manifest`
to 349528 base64 characters before Core decodes it.

The two manifests have their own error codes, kept from earlier releases:

| Document | Field | Refused with |
|---|---|---|
| Registration manifest | `manifest` | `400 plugin_manifest_invalid` |
| Plugin manifest (`plugin-manifest.json`) | `plugin_manifest` | `400 plugin_package_manifest_invalid` |
| Plugin manifest missing although the plugin has one | `plugin_manifest` | `409 plugin_package_manifest_required` |

A package's trust counts only once the running plugin proved the package at
an activation of the installation, which holds while the installation is
active or disabled. Until then anyone with `plugin_manager_write` could have
registered the plugin manifest with a key of his own, so an installation
that is installed, new or reinstalled, or uninstalled uses the trust file;
Core does not record whether an uninstalled installation was ever activated.
This costs two things:

- A grant that only the package trusts is imported once the installation is
  activated. Without a trust file, a bundle imported before is refused.
- A revocation snapshot imported while the installation is uninstalled does
  not reach it. Import the latest snapshot again once the reinstall is
  activated; snapshots are complete, so that restores every revocation.

An upgrade switches the trust together with the package, when the activation
reads the successor's digest from the running plugin; the target of an
upgrade never brings trust before. A successor that drops a key turns that
key's grants `untrusted` at the switch, so a package keeps a retiring key,
with `valid_until` set, until its grants are renewed. The installation read
shows the trust that counts in `entitlement.trust_source`: `package` or
`operator_file`.

Revocation state belongs to a plugin. A revocation snapshot is verified
against the trust of every plugin with an installation that is not purged,
like a grant: its issuer must be trusted for that plugin. It is imported for
each plugin whose trust it verifies against; an uninstalled installation
counts with the trust file, so a reinstall of a plugin that uses the file
stays revoked. Its sequence and completeness are checked against that
plugin's earlier snapshots only. Snapshots imported before revocations were
kept per plugin keep revoking every plugin's grants, but they do not bind a
plugin's own snapshots. So a plugin that uses the issuer ID of the trust file,
or of another plugin, with keys of its own never revokes the other plugins'
grants, and their snapshots never make its own stale.

## Grant scope

A grant either names one organization (claim 8) or none. Without an
organization it is installation-wide: it covers every organization of the
installation that has no current grant of its own, including organizations
created later. A valid organization grant, including grace, takes precedence
without combining its features with the installation-wide grant. When the
organization grant expires after grace or is revoked, a valid or grace
installation-wide grant takes over. A future or unverifiable organization
grant does not trigger fallback. A valid renewal restores the organization's
own grant, and both scopes retain their grant, revocation and audit history.
Enablement, compatibility and IAM checks still apply independently.

Feature activations stay per organization, under whichever grant covers it.
A grant with a higher sequence
replaces the current grant of the same binding: plugin, installation and
organization for an organization grant, plugin and installation for an
installation-wide grant.

An installation-wide grant may carry the limit `organizations` (claim 10, 1 to
2^63-1). Core then refuses to enable an organization beyond it, with
`409 plugin_organization_limit`: an explicit enablement, a switch to
organization mode `all` (refused as a whole) and the automatic enablement of a
new organization, which is still created but listed as pending. Disabled
enablements do not count, and an organization with a grant of its own counts
like every other: the limit caps the organizations the installation serves.
The limit of the current installation-wide grant applies whatever its state.
An import never removes an enablement; if the installation already has more
enabled organizations than a newly imported limit, they stay, and further
enablements are refused until the number is below it.

Reads show which grant covers an organization. Discovery and the plugin's own
preflight carry `entitlement.grant_scope` (`organization` or `installation`,
absent without a grant). The Plugin Manager's installation read carries, for a
package that requires a licence, `entitlement.installation_grant` and
`entitlement.enabled_organizations`, `entitlement.trust_source`, and on each
enablement the covering `entitlement_grant` with issuer, issuance, sequence,
features, limit, validity and its state under the current trust.

## Feature states

Each declared feature has one effective state per organization. Discovery
returns it as `entitlement.features.<feature>.state`, after selecting the
covering grant as described above.

| State | Forward work | Read, export, cancel, rollback |
|---|---|---|
| `valid` | allowed | allowed |
| `grace` | allowed, with a warning | allowed |
| `expired`, `revoked`, `untrusted`, `not_yet_valid` | refused, `409 plugin_not_entitled` | allowed if the feature was activated under a grant |
| `not_entitled`, `missing` (no grant for this binding) | refused, `409 plugin_not_entitled` | refused |

`untrusted` means a persisted grant no longer verifies against the plugin's
current trust, for example after a key was removed from the trust file or
from the served package, or the mode changed. Expiry is
monotonic: after Core has observed `grace_until`, moving the clock back does
not restore forward work.

## Grace warning

While a feature is in `grace`, forward work still succeeds and Core adds a
machine-readable warning. The `code` is stable (`plugin_entitlement_grace`);
`message` is display text; `grace_until` is the earliest grace end among the
listed `features`. The same `PluginEntitlementWarning` object appears in:

| Where | Field |
|---|---|
| `GET /orgs/{orgId}/plugins` (contributions) | `items[].entitlement.warning` |
| `GET /orgs/{orgId}/plugins/{pluginId}` (capability) | `entitlement.warning`, and `admin_action` carries the message |
| `GET /orgs/{orgId}/plugins/{pluginId}/entitlement` (service preflight) | `entitlement.warning` |
| `POST /orgs/{orgId}/plugins/{pluginId}/invoke` | `entitlement_warning`, when the operation's required feature is in grace |
| `POST /orgs/{orgId}/plugins/{pluginId}/operations/{operationId}/deployments` | `entitlement_warning`, when the service action's feature is in grace |

The warning never changes authorization. Clients (Console, CLI, Terraform
provider, plugins) should show `message` and `grace_until` wherever they show
the operation's result. After `grace_until` the covering grant is selected again.
If no current grant covers the feature, forward work is refused as in the table
above.

## Start-up and import: what can stop Core

A plugin failure degrades only that plugin, and an expired or missing licence
never affects Core functionality. Core therefore never refuses to start because
of entitlement material, and an import never fails because of one document:

- the trust file is missing, unreadable, a symlink, too large, malformed, or of
  the wrong trust class for the mode (for example development trust in
  production mode);
- a bundle is imported while neither the trust file nor any installed package
  brings trust, or is malformed;
- a grant is a development grant in production mode, belongs to another or a
  removed installation or to another organization, is signed by an unpinned
  key, is tampered with, conflicts with an already imported grant, or reuses
  an issuance ID another grant of its issuer holds;
- a revocation snapshot fails verification or import.

Every signed document stands on its own signature: a rejected one is skipped
and the others in the bundle are still imported. Skipping is safe because an
unverifiable revocation revokes nothing, and a binding without a newly
imported grant keeps its persisted decision, which Core verifies again on every
use. A trust problem is logged at start-up at error level as
`Plugin entitlement material was not applied; affected plugins stay unentitled`
with a stable `diagnostic` field; an import returns its problems in
`diagnostics[].code`:

| `diagnostic` | Cause |
|---|---|
| `plugin_entitlement_trust_rejected` | The trust file could not be loaded or parsed for this mode, or a stored package trust no longer parses; that plugin's grants show `untrusted`. |
| `plugin_entitlement_bundle_rejected` | The bundle could not be parsed, or neither the trust file nor any installed package brings trust. |
| `plugin_entitlement_grant_rejected` | A grant (by index) failed verification, has no exact installed binding, or was not imported. |
| `plugin_entitlement_revocations_rejected` | A revocation snapshot (by index) verifies against no installed plugin's trust, or was not imported for one plugin. |

The grant detail is deliberately coarse and does not say which binding or which
check failed. The affected plugin reports `not_entitled` (no grant) or
`untrusted` (persisted grant no longer verifies) in discovery, refuses forward
work with `plugin_not_entitled`, and keeps read, export, cancel and rollback for
features activated under a grant. Core-only operations are unaffected.

Core configuration that is not entitlement material still fails fast, because
it describes Core itself and affects every plugin equally: an invalid
`PLUGIN_ENTITLEMENT_MODE`, the Plugin Manager refresh interval, the first load
of the Plugin Manager state, the plugin assertion signing key
(`PLUGIN_SIGNING_KEY_FILE`), the plugin CA bundle (`PLUGIN_CA_FILE`), the fixed
Data Plane plugin port and `PLUGIN_EVENT_JOURNAL_RETENTION`. An installation
whose stored state no longer validates is not served and is logged; the
others are.

Uninstalling a plugin or removing an organization therefore no longer requires
removing its grant from the bundle first; the stale grant is skipped with
`plugin_entitlement_grant_rejected`.
