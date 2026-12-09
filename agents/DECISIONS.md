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
  plugin-CA-only roots were built on 2026-12-03 (below), an origin allowlist
  stays open.

## 2026-12-02: Retiring job Runners in Core

The owner retires every Runner type except `native-agent`, once and for good,
through a setting in the Data Plane's deployment settings (not the chart, not
an environment variable). Afterwards job Runners do not exist for the
installation, the hand-over keeps working, and the next release deletes the job
Runner code, so Core adds as little as possible. Design:
`claude/ABLOESUNG-ENTWURF-2026-12-02.md`, section 3 "CP"; its four open
decisions were accepted as recommended.

- Core mirrors `job_runners_retired` in its maintenance mirror (schema 69),
  learned with the revision from `/internal/installation-maintenance`. A missing
  field reads as false, so an older Data Plane never retires anything in Core.
  The mirror loop now runs without the plugin host. The mirror lags only on the
  permissive side; the Data Plane is the one refusal that matters.
- Core refuses with `job_runner_retired` at three points: registering a
  non-native Runner (before any secret reaches Vault), `refresh_runner`
  choosing a job Runner for an Environment without a Runner, and changing a job
  Runner's state storage configuration. Other updates, deletes and rules stay
  allowed. An Environment that has a Runner may still be refreshed onto another
  job Runner: the way out of `current_runner_differs` needs it (rules back to
  the Runner that wrote the state head, refresh, rules to the agent, hand
  over), and the Data Plane's single Deployment insert refuses every job Runner
  anyway. Refusing that move stranded such Environments after the switch with
  only a database edit left (review D1). The state configuration is frozen
  because the hand-over compares its current value; after the switch an edit
  could only make that check pass while the agent starts from empty state
  (review R1). Resending the unchanged configuration stays allowed.
- The mirror is read through `Databaser.JobRunnersRetired(ctx, optionalTx)`, not
  through `ReadInstallationMaintenance`: refresh_runner already holds a
  transaction, and a second one from the same pool can deadlock under
  `MaxOpenConns`; the mock-based unit tests also stub a Databaser method.
- `refresh_runner` no longer moves an Environment that has a Runner onto a
  native agent (it answers 409 with the hand-over command), and an Environment
  that never had a Runner adopts the agent as if created now
  (`native_first_eligible`, `provider_state_required=false`). Adoption is safe
  because the Data Plane compiles a Deployment only after refresh_runner gave
  the Environment a Runner, no writer clears `runner_id` (COALESCE, hand-over,
  insert) and a referenced Runner cannot be deleted. As a net, adoption is
  refused when Core holds a record that requires the state: an admission not
  sealed absent, or a plugin dispatch settled with an effect (the two writers
  of `provider_state_required=true`). An open dispatch does not count, because
  Core records a plugin Deployment's dispatch before the Data Plane calls
  refresh_runner. Both records settle under the Environment admission lock,
  which adoption therefore takes. The review asked to block on any dispatch;
  that would have refused the adoption a Rollouts Deployment triggers.
- Refresh refusals keep the generic `HTTP-409` code except `job_runner_retired`:
  the design defines no code for "hand over first", and the message names the
  command. The preview keeps the design's grouping by organization, which the
  Console and octl render; the review suggested flat lists.
- The hand-over accepts `delete_failed`, so an Environment whose destroy the
  retired job Runner cannot run is handed over and deleted again.
- The plugin maintenance report names its own revision and enabled fields
  instead of embedding the mirror struct, so plugins neither receive the new
  field nor report it back as false in maintenance-status.
- The preview `GET /platform-settings/job-runners` is a Core read next to
  maintenance-status (`platform_settings_read`, `no-store`, one repeatable-read
  snapshot, 1000 rows per list, `truncated`).
- Migration 69 leaves a gap after 66 on purpose: licence trust owns 67 and 68.
  goose accepts gaps in the embedded set, but not migrations applied out of
  order: `migrate` runs `goose.UpContext` without `WithAllowMissing`, so a
  database at 69 refuses a later binary with 67 and 68 ("found 2 missing
  migrations before current version 69"). Merge licence trust first, then this
  branch, and reset every database that applied 69 without 67 and 68 (the
  stacks that ran this branch alone, including the Data Plane's end-to-end
  stack). `TestPluginPipelineMigrationHistories` pins the latest version, now 69.
- No release note: release notes are written per version at release time and
  the hand-over added none either.
- The mirror takes the retirement at a revision it already holds, because
  retirement is one-way: an older Core may have mirrored the revision of the
  switch, or schema 69 went down and up again. Any other difference at an
  unchanged revision is still refused (review D4); before, the mirror wedged
  and every plugin's maintenance read answered 503.
- `AdoptNativeRunner` refuses an Environment that has a Runner by itself (a
  guarded update and a rows-affected check), as a second line behind the
  caller's check under the row lock.
- The mirror loop logs when it starts failing and when it recovers, nothing in
  between: it polls every 2 seconds, a Data Plane without the endpoint is
  normal during an upgrade, and the code base has no rate-limited logging to
  reuse. Only this loop changed; the other `runEvery` jobs still log every
  failure, at intervals of 15 seconds or more.

## 2026-12-03: Plugin backends trust only the plugin CA

Owner approval (2026-12-03, answer to the R1 question of the licence trust
review): "Ist eine Plugin-CA gesetzt, vertraut Core für Plugin-Backends nur
noch ihr", accepting that installations whose plugin backend serves a
certificate from a public CA break. Plan review and diff review by fresh
read-only agents.

- One rule for every request to an installation's backend origin: status
  reads (the activation proof), operation calls and maintenance reads. They
  already shared `gateway.Client`. Status-only would leave an installation
  that works until its next plugin upgrade fails; one rule fails at the Core
  upgrade, where operators look, and is one sentence to explain.
- Rule: a configured plugin CA bundle is the only trust for plugin backends;
  without one, the platform roots. `PluginBackendRoots` is a pure function
  that takes the platform pool from main, so a test can stand a test CA in
  for a public one. `SSL_CERT_FILE` was rejected as a seam: the system pool
  loads once per process, so tests would depend on order.
- The Data Plane port no longer trusts the plugin CA. It is not a plugin
  backend (operator-set `DATA_PLANE_URL`), and every other Core call to the
  same URL (the generated Data Plane client, the maintenance read) already
  trusted the platform roots alone, so no working installation depends on
  it. Keeping it would have needed a second pool rule that serves nothing.
- An empty `PLUGIN_CA_FILE` stops Core at startup instead of meaning "no
  plugin CA": a newline-only file already did, and the chart always sets the
  variable, so an empty Secret key was the one quiet way to switch the
  mitigation off. The cost (Core down on such an install, `Recreate`
  strategy) is named in the release notes with the pre-upgrade check. An
  unset or empty variable still means no plugin CA.
- Not built, left open: re-proving installations activated before the
  upgrade (release notes ask operators to check refused backends); proxy
  handling (documented `NO_PROXY`; changing it is the owner's call);
  stricter PEM parsing (could lock out bundles that work today); the
  maintenance status with the plugin host off still reads plugin backends
  with the platform roots (Core reads no plugin CA then); the origin
  allowlist.
- The plugin CA path keeps `os.ReadFile` with a `#nosec G304`: confining it
  like the entitlement file reader would refuse symlinked files that work
  today (Secret volumes without `subPath`).

## 2026-12-03: State guard in the step catalogue

- The product owner decided that operators' own pipelines may include the
  Data Plane's state guard. `pipelineapi.TrustedTools` lists `state-guard`
  (phase `pre_plan`, required capability `state.guard.v1`); `ValidateRecipe`
  allows it only in `apply` recipes and at most once: a reviewed recipe's exact
  Plan is approved by a human anyway, and agents refuse the guard there.
- Plugin pipeline choices treat it as native-only: a job Runner listing the
  capability still cannot run the built-in step, and the Data Plane refuses
  that pairing.
- Order of activation: Core's server reads the catalogue from the published
  shared module (no local replace since `64328c4`), so the entry takes effect
  in Core only after a shared release with it and a `go.mod` bump. An older
  Data Plane refuses a recipe with the step and with it the project's whole
  pipeline list, so every Data Plane is upgraded before such a recipe is
  published.


## 2026-12-04: Final RC maintenance, Codex

Mirror normalized off/drain/pause while preserving legacy enabled, revision and one-way retirement; drain permits only verified operation continuation and durable receipt replay. Count operation grants and parked work for readiness; require level echo from operation plugins.

The downgrade takes ACCESS EXCLUSIVE on the policy table before checking drain, preventing an operator write between the refusal check and column removal.


## 2026-12-04: Native Runner retry contract

- Require receipt for new or changed native post-Apply catalogue entries. Preserve the existing generic validator for reads and unrelated updates of stored profiles.

## 2026-12-04: Plugin host transport verification

- Exercise the bootstrap function used by the enabled host path. Continue to obtain platform roots from the system pool in the server entry point and keep the configured plugin CA exclusive for backend clients.

- Keep the 3 trust checks in one startup integration test. Swap the certificate chain at the same fixture address so network routing and request content cannot explain a rejection.
