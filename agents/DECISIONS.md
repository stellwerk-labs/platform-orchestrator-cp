# Decisions

- Add a nonpublishing manual mode to the existing CI workflow, reusing all four
  source gates rather than duplicating them. Require an exact existing tag/source,
  authenticated signature/ref checks, matching workflow bytes and an explicitly
  reviewed nonempty history base. Exclude both publishers before any write job.
- Preserve the automatic stable tag owner. Lightweight stable tags are exact
  authenticated ref bindings, not signed-tag evidence; RCs and annotated stable
  tags still require verified tag signatures.

- Preserve the complete pinned Distroless base and BuildKit SBOM/provenance.
- Reproducibility compares actual platform payload manifests/configurations/layers/binaries/notices. Attestation and full index variance is recorded, not suppressed.
- Collect production notice graphs separately for each Linux architecture and all shipped executables. Restrict SDK classifier exceptions to exact declared module identities and verified legal bytes/source provenance.
- The application's classifier prefix may cover only its own root module and exact shared SDK from the same source checkout. Other similarly prefixed module identities fail; the own SDK receives the actual source root LICENSE explicitly.
- The sole binary false-positive policy is bound to an exact reviewed finding, adjacent source literal hashes, ELF architecture, dependency version/checksum, no replacement and Go toolchain metadata. Ordinary-file scanning has no such exception, and artifact-owned ignore controls are rejected.

## Exact public reciprocal-source scan parity

- Reuse the reviewed DP seven-file policy without broadening any identity,
  version, checksum, complete-file hash, logical path or finding-set boundary.
  Preserve source/legal bytes and strict metadata, binary and path scans.
- This isolated scanner is an independently pinned qualification tool. The
  existing CP image retains its actual e8e5ace source identity; new scanner
  commits do not authorize relabeling or claiming a different public release.

## Canonical Environment deletion policy, CP54 (2026-11-03)

Persist a constrained nullable force/delete-rules pair without backfill. Public
DTOs expose one optional read-only object. Explicit DELETE merges true flags by
OR and writes status/outbox in one transaction. Destroy-only admissions lock the
row and recheck current policy on new and replayed requests. Existing authorized
work may finish after escalation. Final deletion uses canonical rule policy and
can bind the lifecycle UUID. Unknown deleting/delete_failed rows require explicit
re-deletion even for unbound internal callers; only active/unbound trusted direct
force deletion retains its legacy fallback. No DP policy table or plugin change.

## Installation settings and Provider retirement

- Retain the breaking Provider retirement DELETE202 contract and major application version. Require complete compatible managed-state proofs before physical deletion. Mirror installation maintenance inside effect transactions and admit only exact package upgrade operations while paused.


## 2026-11-12: qualified release handoff pilot

- One read-only producer retains both complete builds and all artifact qualification, then seals the original OCI archive and evidence for the existing RC and stable publishers.
- Preserve source, workflow, event and original producer-attempt identities across publisher-only reruns. Existing publication protections, collision refusal and cryptographic/anonymous checks remain.
- Reject a stale stable publisher before reservation when a newer stable release is already latest. Preserve existing concurrency; no additional lifecycle lock or release framework.


## 2026-11-12: CP catalogue summaries and database TLS

- Preserve existing permissions, confirmation and default behavior. PostgreSQL TLS is opt-in through `DATABASE_SSLMODE`; use existing driver and certificate mechanisms.
- Catalogue filters use complete optional summaries, omit version data for core-only readers, and keep unavailable distinct from false. Verification remains unimplemented; its filter is intentionally present with an explicit limitation.

## 2026-11-13: Plaintext deployment log privilege

Plugin-owned Deployment logs require `deployment_logs_read`; outputs retain `deployment_read`. Both use the exact environment resource and independently held organization fallback for retained history after environment removal. Plugin service and admission-checker identities remain denied before IAM. IAM must ship the new exact-grant-only permission first; canonical Admin (`manage_all`) retains access, Viewer/Deployer require an explicit delegated role. No plugin capability or operation grant substitutes for Core permission.

## Native pipeline source export

Prepare Native pipeline application changes as a source export with all product code, tests, documentation and release controls retained.

## 2026-11-25: Pipeline RC documentation

Mark Deployment Pipelines as an RC feature, separate from the current stable release.
Preserve direct Apply as the built-in default; publishing a recipe alone changes no default.
This documentation correction changes no runtime, schema, dependency or RC version
and does not invalidate the existing functional qualification.

## 2026-11-25: HTTP integration security and identity contracts

Keep the value-free public schema-validation envelope and server-issued Runner
UUID authority. Integration expectations verify the exact safe JSON response and
checked stable registration identity without changing application behavior.

### PostgreSQL package execution budget

Keep package-level PostgreSQL integration budgets separate from individual
operation deadlines. Extend the package and surrounding CI envelopes to cover
the measured full suite; preserve all per-test and runtime limits.


## 2026-11-25: Forward pipeline release candidate

Preserve the previously published candidate tag and note. Advance this candidate to rc2 after the narrowly scoped integration-test correction; the application runtime is unchanged. Documentation availability corrections do not invalidate product qualification.

## 2026-12-01: Environment custody hand-over in Core

Core commits a hand-over the Data Plane prepared under its own Environment lock;
Core's record is the truth both sides recover from. One record per Environment,
no hand-back. The Native checks start at the record instead of rewriting history.

- A refusal names the first failed precondition in the existing `error` code
  envelope, like `environment_busy`, rather than introducing a blocker list.
- The record lists the plugin dispatches settled at the hand-over: dispatches
  carry no admission epoch, and their transaction-start timestamps cannot be
  ordered against the hand-over's lock.
- A replay needs no current actor authority so the Data Plane can confirm a
  timed-out hand-over. A fresh hand-over rechecks `runner_write` with the strict
  actor check that refuses the system user and the organization-token bypass.
- The model takes the API's Runner rule selection as a callback inside its
  transaction and qualifies the target with `checkNativeExecutionTarget` on the
  Environment as the hand-over leaves it; no selection or qualification code is
  copied.
- `LEGACY_RUNNER_RETIREMENT_ENABLED` does not exist (`config.go:8` is the Provider
  retirement switch). Creating a new operator switch is left for a decision.

## 2026-12-02: Licence trust per plugin ID in Core

The licence trust of a plugin comes from its signed package, not from the
registration manifest: `register-package` checks no signature, so trust there
would let a Plugin Manager writer license himself. The package manifest's
SHA-256 is the digest the running plugin proves at activation, so bytes
registered under it are the package's own.

- A package's trust replaces the operator file for its plugin, never a union.
  A trust of another class than Core's mode verifies nothing, without falling
  back to the file. Trust comes from the served package only, so it switches
  at activation and never from a pending upgrade's target.
- Every trust issuer must name exactly the package's plugin. Shared issuer IDs
  stay allowed because revocation state is per plugin; migrated rows keep the
  empty plugin ID and today's meaning. A snapshot verified for no installed
  plugin is reported and skipped; it has no grant to revoke.
- The package manifest is decoded leniently (the runtime owns its schema);
  its entitlement must equal the registration manifest's exactly, an absent
  declaration included. Refusals use the new code
  `plugin_package_manifest_invalid`.
- Beyond the plan: schema 68 also checks the stored bytes against the digest,
  and both migrations refuse a downgrade that would discard their data; a
  revocation import's audit names its plugin. `GrantStatuses` takes the parsed
  package trust in the behaviour commit instead of the package in the refactor.
- Revocation state is never verified again at a decision, so a package never
  proven at activation must not write it: a Plugin Manager writer could
  register a manifest with his own key and make every later genuine snapshot
  stale, even after a purge. The owner decided: a package's trust counts, for
  grants, revocations and the read alike, only while its installation is
  active or disabled. Core records no reliable proof for an uninstalled
  installation (uninstall works from installed, the status observation keeps
  only the last attempt, only the audit JSON tells), so the reinstall of a
  package-trust plugin needs the latest snapshot imported again.
- The licence tool draws issuance IDs at random (UUIDv4), so another plugin's
  issuer cannot take one in advance. Grants stay keyed per issuer; a copied
  issuance ID is a per-grant rejection instead of a failed import.
- `"trust": null` stays refused; the runtime has to match.
- Second review round, decided by the owner: a revocation snapshot verifies
  only for a plugin its issuer's `plugin_ids` name, and the import checks a
  plugin's snapshots against its own rows only; migrated rows keep revoking
  at decisions and reads. Revocation rows are only ever added, so the import
  check against migrated rows protected nothing a decision does not enforce,
  and it froze partners that reuse an issuer ID.
- Names: plugin manifest (`plugin-manifest.json`) and registration manifest.
  The released codes stay: `plugin_manifest_invalid` for the registration
  manifest, `plugin_package_manifest_invalid` for the plugin manifest, and
  the new `plugin_package_manifest_required` follows the latter.
- Once a plugin has a package with a plugin manifest, later packages need
  one, so a writer cannot bring the operator file back. The bytes are
  write-only. A push body is limited to 2 MiB by a route-specific pre
  middleware, because the request validator decodes the body before route
  middleware runs.
- The activation proof can be forged by a writer who controls an HTTPS
  endpoint with a publicly trusted certificate. Documented in the ADR;
  plugin-CA-only roots and an origin allowlist stay open.
