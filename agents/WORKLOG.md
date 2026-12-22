# Worklog

## Nonpublishing exact-source release verification

- Added `tests_only` and explicit history-base inputs to the existing workflow.
  Manual source gates require the selected identity preflight; normal PR/main
  behavior and all candidate/stable publisher dependencies remain intact.
- Added real signed Git fixtures and bounded job-selection truth tables, covering
  wrong/missing/unsigned tags, untrusted keys, unsigned source, workflow drift,
  empty/nonancestor ranges and the existing lightweight stable tag convention.
- Added operator documentation for exact inputs, configuration readbacks and
  evidence limits. See DECISIONS.md and LEARNINGS.md for trust and history rules.
- Local helper, candidate, stable and workflow contracts are the verification
  scope. No application, schema, image, hosted run or publication is changed or
  qualified by these controls alone.

## Complete raw tar metadata coverage

- Retain every raw layer header, PAX extension, padding and trailing byte in a
  separate metadata stream, excluding only regular bodies already retained and
  inspected separately. Validate monotonic body offsets and exact body sizes.
  Keep the existing binary-only policy bound to per-file executable evidence.
- Real OCI fixtures with seeded credentials in arbitrary PAX metadata and after
  tar EOF both reproduced the gap before the correction. Mandatory strict scans
  reject both afterward without printing their values. Whiteout coverage remains.

## Organisation licence fallback

- A valid or grace organisation grant keeps precedence. Expired or revoked
  organisation grants fall back to a valid or grace installation grant without
  merging feature sets or deleting grant, revocation or audit evidence.
- Operator status, discovery, service preflight and transactional effects use
  the same scope-selection rule. Disabled or incompatible installations remain
  blocked. All enabled organisations count against the soft enablement limit;
  a lower renewal limit does not disable existing organisations.
- Imports hold an exclusive transaction guard across document savepoints;
  decisions hold its shared counterpart through their effects. Effect and
  discovery transactions explicitly use READ COMMITTED, independent of a
  session's default isolation.
- Unit, real PostgreSQL/API, concurrent revocation and rejected-document tests
  cover these rules. Overlay mutations demonstrate that the fallback and
  isolation regressions fail when their fixes are removed. No schema change.

## Immutable BuildKit SBOM generator

- Pinned BuildKit's existing SBOM generator to
  docker/buildkit-syft-scanner@sha256:ae4f3b554449e7e25548e7d8ccc029d17357348e30c6e3df01b92bc93654d6a9
  in both candidate/stable builds and any existing dependency-seed pair.
  Official registry descriptors verify the index and Linux amd64/arm64 manifests.
- Preserve maximum provenance and all SBOM attestations. This existing generator
  is distinct from the unchanged external Syft 1.54.1 image used after inspection.
  Workflow contracts require the exact generator pin and reject mutable sbom:true.
  No build, push, or publication was executed for this tooling correction.

## Exact ORAS installer version validation

- Corrected shell ERE escaping in the Linux ORAS1.3.4 installer. The regression executes the actual installer expression with valid and invalid version output, rejecting wildcard dots and version suffixes without changing approved tool/version/archive checksums.

## Server artifact foundation

- Added pinned image bases, deterministic Go build settings, architecture-specific /licenses collection, exact SDK source-license provenance, and safe OCI payload inspection/scanning.
- Added helper fixture tests with mandatory pinned go-licenses and gitleaks, including both architectures, changed/missing legal content, binary secrets and whiteouts.
- Fixture/static evidence only. Production builds, hosted suites, public SDK resolution, independent full-image reproducibility and cryptographic attestation verification remain separate required evidence.
- See DECISIONS.md and LEARNINGS.md for the scope and tool limitations.

## Prepublication artifact wiring

- Candidate, stable and existing dependency-seed publishers now build complete local OCI layouts, preserve BuildKit SPDX/provenance, rebuild without instruction cache, inspect/scan both payload sets, compare actual platform bytes and generate pinned offline Syft SPDX before publication.
- ORAS copies the exact inspected layout with unchanged attestation/index bytes. BuildKit itself is digest-pinned; source epoch and gzip/media settings are explicit. Evidence distinguishes platform equality from envelope/index variance.
- Existing human-review environments, repository/event guards, strict suites and duplicate-destination checks remain. No publication was executed as part of implementation.

## Scope and checkout portability corrections

- Restricted the application-prefix exception to its root module and exact same-checkout shared SDK, shipping the actual own SDK license explicitly. Similarly prefixed external modules fail closed. Mandatory helper tests and shell checks passed.
- Made workflow contracts identify the exact component module from go.mod rather than checkout directory name. Added a neutral source-checkout regression and unknown-module rejection, preserving DP publisher and IAM migrator assertions in isolated private CI.

## Exact nullable legal-notice correction

- Reused the reviewed client collector's exact nullable v1.2.0 module checksum, original header hash and authoritative Apache-2.0 supplement hash. Preserve original bytes and record the supplemental source separately; reject replacements, different versions, hash changes and prefix collisions. Other unknown licenses remain fatal.
- The native IAM production graph does not include nullable. DP production does, and CP uses the DP SDK. No exception is silently extended to nullable v1.1.0.

## Strict binary scanner qualification

- Added a source/hash/buildinfo-bound exception for the actual IAM migrator's compiler-adjacent benign validation literals. Keep raw Gitleaks reports only in memory, fail malformed/tool-error/unapproved findings, and report sanitized policy/count only.
- Added real Go ELF and mutation/additional-secret regressions, plus artifact inline-allow and ignore-file suppression regressions. Reject artifact ignore files and isolate stdin scanning. Deduplicate identical raw/merged bytes and batch non-ELF binary strings without exceptions.
- Helper tests cover notice collection and architecture targets unchanged. Production OCI scanning, Syft and independent payload reproducibility are separate evidence and must be recorded from actual runs before qualification.
- Added no-exception relative-path secret scanning. Shared OCI reference validation now protects Syft platform copies and all dormant image publishers from digest-only descriptor/media-type loss; wrong index/platform/media-type regressions fail closed.

## Complete compressed-layer metadata scanning

- Reproduced scanner bypasses in arbitrary PAX metadata and post-tar trailing
  bytes, then retained every non-regular-body tar byte alongside the separately
  inspected original file bodies. Actual seeded credentials now fail closed.
- Reproduced gzip FNAME metadata bypass. Added bounded RFC 1952 member decoding
  with zlib CRC/ISIZE validation, retaining optional fields, fixed headers,
  header checksums, trailers and inter-member padding for strict scanning.
  Legitimate Distroless FNAME layers remain supported.
- Real two-member OCI tests cover independent FNAME, FCOMMENT and FEXTRA
  credentials; malformed members and output/metadata/member bounds fail closed.
  Scanner logs never contain fixture credentials. Actual final artifact rescans
  remain required; helper evidence does not qualify different artifact bytes.
- The new raw stream exposed the public Distroless container home. Exempt only
  exact `/home/nonroot/` from the developer-home pattern, never from secret or
  other concrete scans. Private homes and a credential under that path fail.

## Isolated CP public-source scanner parity

- Based this separate branch on e8e5ace0d5ac9332c26d490c293f077ec75e95bf.
  Original release/control worktrees, contexts and tar archives remain frozen.
- The real tar-built CP image produced exactly 82 findings from the same seven
  public files verified for DP. Every file hash, module version/sum, logical
  path, rule/location and per-file count matches the existing reviewed policy.
- Ported only the three DP scanner/test files' exact delta, byte-identical to
  DP afterward. All 30 helper tests pass, with strict negative regressions.
- Actual unchanged CP image export rescan passes in 65.48 seconds, accepting
  exactly 82 public-source findings and zero binary exceptions. This does not
  replace root's separate artifact/SBOM/publication review.
- Independently compared every other tracked file with the frozen source:
  Go/schema/modules, Dockerfile, production build/notice helpers and the sole
  Go embed pattern (model migration SQL) are unchanged. Root decides image
  qualification and any later source/CI repin; no new source identity claimed.

## CP54 force-deletion race correction, local qualification (2026-11-03)

Prepared an isolated descendant of published RC2 05b16ecd, preserving that tag and
SDK3.1.0. Added canonical nullable deletion policy, monotone retry semantics,
Destroy row/replay fences, stale status protection, final UUID binding, all model
projections, and generated optional DTO/query fields for proposed SDK3.2.0.
Corrected outcome-acknowledgement API descriptions. Real isolated PostgreSQL race
tests cover legacy unknown policy, monotone flags, rule choices, same-name UUID
recreation, transaction rollback, admission/replay and stale UPDATE blocking.
Ordinary unit tests, shared tests, pinned generation and CP2.14 lint passed.
Fixture-only failures and final gate receipts are retained under the task's
cp-force-deletion-fix directory. The owned PG fixture was removed; current Core
services, databases, licences and private plugins were untouched. No commit or
publication in this preparation phase. See LEARNINGS.md and DECISIONS.md.

## Published SDK3.2.0 application pin (2026-11-03)

After Root published the immutable shared/v3.2.0 tag from a7f97118, pinned only
the application's CP shared module from3.1.0 to3.2.0, with authenticated public
proxy/SumDB sums. No local replacement, workspace or dependency-library change.
The published shared tree1517080d remains byte-for-byte unchanged. Updated final
and RC3 notes for schema54 and the now-public SDK; earlier RC2 notes are intact.
Normal generation/tidy, make test-unit (including shared tests), module verify,
vet, source-security and pinned lint2.14 passed with GOWORK=off. Source-security
reported zero affected vulnerabilities and three non-reachable required-module
findings. Exact app-pin receipts remain in cp-force-deletion-fix/application-pin.
No PG rerun was needed for the module pin and notes. Actual matching CP/DP local
lifecycle integration, clean source signing and new candidate artifact proofs
remain separate Root-controlled gates. No public mutation by this agent.

## Installation settings and Provider retirement

- Prepared Provider retirement and installation maintenance barriers, generated optional SDK metadata and coordinated v4.0.0 notes. Security/compiler maintenance remains a preceding separate commit. Root dependencies use independently published shared SDKs without sibling replacements; see DECISIONS.md and LEARNINGS.md.


## 2026-11-12: local qualified artifact handoff preparation

- Separated stable version admission, shared read-only OCI qualification and original-byte publication; added `make release-checks`, `make release-status RUN=...` and `docs/release-handoff.md`.
- Local validation: 67 release contract tests, Bash syntax, ShellCheck, Python/YAML parsing, workflow DAG and whitespace checks passed. Independent planning, green and final clean-code reviews passed after correcting stale-version retry handling.
- Actual hosted artifact transfer, publisher-only rerun and release behavior remain pending the next authorized release trial. No remote publication is claimed by these local checks.


## 2026-11-12: CP catalogue summaries and database TLS

- Implemented the requested local change with targeted tests and documentation. Independent planning, green and final clean-code reviews passed after correcting partial-summary availability and removing an unsupported mTLS mount example.
- TLS configuration was exercised against real PostgreSQL; UI and complete-history/permission boundaries were tested. Hosted release qualification and immutable public schema/image pins remain pending. No public publication or live deployment is established by this local checkpoint.

## 2026-11-13: Managed deployment logs, pending commit

Split material authorization by logs/outputs, refreshed OpenAPI descriptions and embedded schema, and exercised both kinds through existing HTTP boundary coverage, including denied plugin identities and organization fallback. See DECISIONS.md for defaults and deployment ordering.

## Native pipeline source export

Prepared the Native pipeline application source export. Public artifact publication and hosted qualification are separate release steps.

## 2026-11-25: Pipeline RC documentation

Prepared customer-facing RC availability and deployment-default guidance without
runtime, schema, dependency or version changes. Focused documentation checks cover
text, links, file hashes and applicable generator templates; the full functional
suite was not rerun because the qualified application code is unchanged.
See DECISIONS.md and LEARNINGS.md for scope and documentation maintenance guidance.

## 2026-11-25: HTTP integration security and identity contracts

Aligned 3 HTTP integration test files with the existing validation-privacy and
Runner-identity contracts. Invalid request fixtures and status assertions remain;
schema failures require exact safe JSON, and create/read/list/update projections
retain checked nonzero server UUIDs. No runtime, schema, dependency or workflow
change. Focused verification and normal hosted qualification remain distinct.
See DECISIONS.md and LEARNINGS.md for the test-maintenance rule.

### PostgreSQL package execution budget

The 3 focused HTTP groups passed all 106 checks. The complete integration-tag
API package passed 267 top-level tests with its 2 existing optional-peer skips;
execution completed in 271.732 seconds. Applied only the reviewed package and
CI budget literals after the isolated fixture was removed. No product, schema,
handler or dependency change; normal hosted release qualification still applies.


## 2026-11-25: Forward pipeline release candidate

Prepared the rc2 README entry and release note after the reviewed, signed test-only correction. The earlier rc1 note and product runtime remain unchanged. Normal hosted qualification and original-public artifact verification are required before the candidate is installable.

## 2026-12-01: Environment custody hand-over (Control Plane)

- Schema 66 `environment_custody_handoffs` and `HandOverEnvironmentCustody`: one
  locked transaction checks every precondition, advances the admission epoch,
  stores the record and makes the Environment Native-first on the target.
- Custody, admission history and plugin history checks start at the record;
  without one they decide exactly as before.
- `PUT /orgs/{orgId}/environment-custody-handoffs/{handoffId}` for the Data
  Plane's admission identity, with dry run and replay; `docs/environment-custody-handoff.md`.
- The retirement switch of the design does not exist; not built.
- Validated against a disposable PostgreSQL (and Vault for the Runner test):
  model and api integration packages, unit tests, lint, `make generate`.
See DECISIONS.md and LEARNINGS.md.

## 2026-12-02: Custody hand-over review follow-ups (Control Plane)

- A test keeps a real admission inside the Environment lock while the hand-over waits and requires `environment_busy` once it commits; it fails if the busy check runs before the lock, which the earlier lock test did not catch.
- `Runner.StateStorageDigest` replaces four copies of marshal, digest and type check; decisions unchanged.
- Validated against a disposable PostgreSQL and Vault: the touched model and api integration tests, unit tests and the CI-pinned lint (v2.14.0). See LEARNINGS.md.

## 2026-12-02: Licence trust per plugin ID (Control Plane)

- `refactor(entitlements)`: bundle candidates and decision verifiers carry a
  trust per plugin, still always the operator file.
- Schema 67 keeps revocation snapshots and revocations per plugin; migrated
  rows keep the empty plugin ID and apply to every plugin. Imports verify each
  snapshot against every non-purged plugin's trust.
- Schema 68 stores `plugin_packages.plugin_manifest`, digest-bound. `POST
  /plugin-packages` takes `plugin_manifest`, refuses it with
  `plugin_package_manifest_invalid`, and attaches it on a re-push.
- Licences verify against the served package's trust when it brings one,
  otherwise the file; the installation read shows `entitlement.trust_source`.
- `docs/plugin-entitlements.md`, both plugin ADRs.
- After review: a package's trust counts only while its installation is
  active or disabled, and a grant reusing an issuance ID its issuer already
  used is skipped with a diagnostic instead of failing the import.
- Second review round: revocation snapshots verify only for a plugin their
  issuer is trusted for, and migrated rows no longer bind a plugin's own
  snapshots (the partner freeze); a stored trust that no longer parses
  degrades only its plugin; one name per manifest; later packages of a plugin
  with a plugin manifest need one; plugin manifest bytes are write-only with
  `has_plugin_manifest` and size limits before decoding; downgrade guards
  lock first; tests for the rules no test pinned; ADR on the limits of the
  activation proof.
- Validated against a disposable PostgreSQL (and Vault for the Runner test):
  model, api (in two halves), pluginmanager and plugin-entitlement-dev
  integration packages, all unit tests, lint, vet, `make generate` without
  drift. Every new test was checked to fail with its rule removed.
See DECISIONS.md and LEARNINGS.md.

## 2026-12-02: Job Runner retirement (Control Plane)

Design: `claude/ABLOESUNG-ENTWURF-2026-12-02.md`, section 3 "CP". See
DECISIONS.md and LEARNINGS.md of the same date.

- `refresh_runner` decides in one switch (`environmentRunner`): Native-first,
  job Runner, hand-over required (409 with `octl environments hand-over-runner`)
  and adoption, where an Environment that never had a Runner becomes
  Native-first on its native agent with known-empty state, refused when Core
  holds an admission not sealed absent or a dispatch settled with an effect.
- The hand-over accepts `delete_failed`.
- Schema 69 mirrors `job_runners_retired` from the Data Plane; the mirror loop
  runs without the plugin host; the plugin maintenance report names its own
  fields.
- With the mirror set, registering a non-native Runner and assigning a job
  Runner answer 409 `job_runner_retired`.
- `GET /platform-settings/job-runners` previews the job Runners and the
  Environments that are not Native-first, per organization.
- A fresh clean-code review led to the flat switch, the explicit adoption
  check (without its "any dispatch" variant), one retirement file, and a
  Runner-less Environment in the refusal test.
- Every new test was made to fail by breaking its production line once.
- Validated: `make generate` without drift, `make test-unit`, golangci-lint
  v2.14.0, `go vet`, the model and api integration packages against a
  disposable PostgreSQL and Vault, and `make test-integration-postgres`.
- Not built here: the Data Plane setting, refusal and e2e test, the CLI, the
  Console and the chart routes.

## 2026-12-02: Job Runner retirement review fixes (Control Plane)

Review: `claude/ABLOESUNG-REVIEW-2026-12-02.md`. See DECISIONS.md and
LEARNINGS.md of the same date.

- D1: `refresh_runner` refuses a job Runner after the switch only for an
  Environment without a Runner, so `current_runner_differs` keeps its way out;
  an Environment on the agent without a hand-over gets a refusal that names
  the hand-over and that way out. The guide documents the remedy.
- D4: the mirror takes the one-way retirement at an unchanged revision, so
  plugins' maintenance reads no longer answer 503 after a schema round trip or
  a mixed-version upgrade.
- R1: a retired job Runner's state storage configuration cannot change.
- `AdoptNativeRunner` refuses an Environment that has a Runner by itself.
- Tests for the ambiguous job and Native rules of a Runner-less Environment
  and for adoption with an unsettled admission; upgrade notes in the guide.
- D2: merge licence trust (migrations 67, 68) before this branch; reset every
  database that applied 69 without them. No code change.
- Not in scope here: D3 and D5 (Data Plane), R2, R4 to R7.
- Each new test failed once against a compiling mutation of its line.
- Validated: `make generate` without drift, `make test-unit`, golangci-lint
  v2.14.0, `go vet`, and `make test-integration-postgres`.

## 2026-12-03: Plugin backends trust only the plugin CA (Control Plane)

Branch `fix/plugin-ca-exclusive-trust-20261203` from `9bc51dd`. See
DECISIONS.md and LEARNINGS.md of the same date.

- `4157434` the Data Plane port gets its own client on the platform roots.
- `894c884` refactor: `PluginBackendRoots`, `NewVerifiedHTTPClient`,
  `LoadPluginCA`; main loads the platform roots once.
- `577322e` an empty plugin CA file stops Core.
- `a1fb0fd` a configured plugin CA is the only trust for plugin backends.
- `f031aaf`, `e328663` ADRs, operator paragraph, 4.2.0-rc.3 notes.
- `8bd9484`, `58c758a` gosec note and comments after review.
- Mutations, each failed its test and was restored: empty-file check
  removed; old pool (platform roots plus CA); CA merged into the real system
  pool; no CA yields an empty pool; `InsecureSkipVerify`; old pool with the
  `Equal` assertion removed (the handshake alone catches it); only the first
  certificate of the bundle.
- Validated: `make generate` without drift, `go mod tidy`, `go vet` (also
  `-tags integration`), `make test-unit` (913 tests, 1 skipped, plus shared),
  golangci-lint v2.14.0 at HEAD, `make release-checks`.
- Not run: both integration tiers. The compose stack leaves
  `PLUGIN_HOST_ENABLED` off and the package integration tests inject their
  own transports, so neither runs this code. `894c884` to `f031aaf` fail
  gosec; fixed in `8bd9484`.

## 2026-12-03: State guard in the step catalogue

`state-guard` joins the recipe tool enum, the editor schema and `TrustedTools` with two `ValidateRecipe` rules; plugin choices refuse it for job Runners. Tests: the shared catalogue test (entry, capability, `apply` only, once) and the plugin compatibility test, each shown to fail with its rule mutated. The Control Plane unit tier also passed once with a temporary local replace of the shared module, to prove the later `go.mod` bump builds. See DECISIONS.md.


## 2026-12-04: Final RC maintenance, Codex

User authorized local implementation, tests, docs and fresh reviews while Claude publishes the previous RC. Mirror normalized off/drain/pause while preserving legacy enabled, revision and one-way retirement; drain permits only verified operation continuation and durable receipt replay. Count operation grants and parked work for readiness; require level echo from operation plugins. Validation: make generate; make test-unit (914 unit tests plus shared); make lint; targeted real PostgreSQL integration with race (model/API/pluginmanager); real DP + Core + new Rollouts + old Drift policy/report qualification. Final older-operation-plugin compatibility check is running. No public actions, dependency additions, train/release-state mutations or Docker test stacks. Full scheduler/final-set cluster upgrade E2E remains pending until artifact qualification is available.

Final validation: make test-unit reports 924 tests and 1 inherited opt-in skip. Migration regression tests passed with race on PostgreSQL16, including legacy enabled=true/false, audit backfill where applicable, and refused downgrade in drain. Independent final review approved the complete diff (5 concepts, no remaining blockers). CP cross-repository policy/report proof also passed against new and old actual Rollouts peers and old Drift. No full scheduler-to-completion or final-set cluster upgrade is claimed.

Final reviewer requested pre-level upgrade coverage; added it and both migration tests passed with race. Review then approved with no remaining blockers. Full scheduler/final-set qualification stays separate from these policy/report and admission proofs.

Final follow-up: fenced maintenance-level downgrades against concurrent policy writers. CP reuses its existing migration-guard concurrency test; DP adds the matching real-PostgreSQL regression. Both race runs passed, and the final reviewer approved the guard hardening without blockers.


## 2026-12-04: Native Runner retry contract

- Both unsafe and read_only registrations returned 201 before the change. The real HTTP/PostgreSQL test now checks Create, PATCH, existing rows and recovery to receipt. Focused protocol tests and CI-pinned golangci-lint 2.14.0 passed. See `DECISIONS.md` and `LEARNINGS.md`.

## 2026-12-04: Plugin host transport test seam

- Moved the existing host initialization block into `configurePluginHost` so a local TLS integration test can exercise the same Gateway, Manager and fixed Data Plane wiring used by startup. The existing per-client roots and nil defaults stay in their owning components. The command, Gateway and Manager unit tests and CI-pinned golangci-lint 2.14.0 passed.

- The startup integration test used disposable PostgreSQL state and 2 independently generated CAs. Manager status and Gateway accepted the plugin CA, and the fixed Data Plane port accepted the platform CA. The inverse chain reached zero HTTP handlers at the same URLs. Integration-tag Go lint 2.14.0 reported 0 issues.

## 2026-12-22: Central Vault

The paths of the auth method and the KV engine are settings now (`VAULT_AUTH_MOUNT`, `VAULT_KV_MOUNT`). The Data Plane reads what the Control Plane writes, so both need the same KV path. The login path comes from golib `hvaultapi` 1.2.0, which also waits for Vault at startup.
