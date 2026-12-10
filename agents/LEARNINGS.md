# Learnings

- Release verification must distinguish signed annotated RC tags from the
  existing stable version owner's lightweight tags. Verify the source signature
  and exact remote ref in both cases; do not silently change the stable publisher.
- Git SSH verification trusts keys listed in allowed signers. A different
  principal with the same key is not an untrusted-key fixture; use a separate key.

- go-licenses v2.0.1 does not recognize the SDK root EUPL text. Exact declared SDK provenance must be handled explicitly; external unknown licenses remain fatal.
- gitleaks directory scans skip binary files. Stream printable binary strings through the same pinned scanner, without saving extracted secrets.
- Standard-library packages have no Go module record. Dependency notice collection must not treat their package paths as external modules.
- Published golib and graph modules use the same EUPL text. Explicit declarations must enumerate actual module identities, never use an owner-wide exception. Prefix-based classifier exclusions need collision guards.
- A content-only private-reference scan misses sensitive names. Scan relative artifact paths and rescan the complete generated evidence staging tree before publication.
- BuildKit local OCI exports need an explicit image name/tag to populate attestation subjects. An untagged export is not qualified evidence and is not a valid substitute in a tagged reproducibility pair.
- Go's adjacent string pool can create a secret-rule match across benign source literals. Require exact per-file evidence and source/build-metadata binding, never suppress a whole rule or binary class.
- Gitleaks8.30.1 always loads the scan target's .gitleaksignore even with --gitleaks-ignore-path /dev/null. Reject artifact ignore files explicitly, disable inline allow comments and isolate stdin scanner working directories.
- ORAS local-layout digest-only resolution can return application/octet-stream and omit image dependencies. Resolve a descriptor-verified root tag, select the platform and verify its destination manifest and blobs. Unprivileged Syft needs a writable mode1777 temporary filesystem and explicit cache location.
- Parsed tar entries omit arbitrary PAX fields and trailing bytes; gzip decompression also discards optional wrapper fields. Scan retained non-body tar bytes and every validated gzip member's wrapper separately from executable bodies.

## Cross-component source-notice parity

- CP's compiled dependency graph includes the same exact public reciprocal
  dependency fixtures as DP. Classify each actual file and module identity
  before porting a policy; matching module names alone are insufficient.
- Scanner-only changes can be reviewed independently of unchanged production
  Go, schema, module, build and embedded inputs. Preserve that distinction in
  image source labels and qualification evidence.

## Integration fixture coverage

- The earlier API/internal release gates did not run `integration-tests/Makefile`
  `test`, which exercises roughly 300 real server/client cases against the
  compose fixture. A passing `internal/...` API suite cannot establish that
  generated client response comparisons or legacy migration round trips still
  match the fully migrated schema. Include this separate suite before treating
  the source as CI-ready.
- Migration round-trip tests must start from a disposable schema at the version
  under test. Running an old Down script directly against the current schema
  crosses later foreign keys and triggers; migration 49 also deliberately
  refuses to discard retained Resource Type snapshots.

## Canonical deletion authority (2026-11-03)

An admission advisory lock does not serialize with an Environment row lock.
Destroy authorization, including exact replay, must lock the same row as DELETE
before reading accepted deletion options. A nullable legacy policy means unknown,
not false. Retained true options must merge monotonically in the row UPDATE, and
stale status writes must be rejected by that same atomic UPDATE predicate.

## Installation settings and Provider retirement

- Accepted retirement is not completed deletion. Readiness requires current identities and revisions across Manager, Data Plane, Runner and plugin reports; overlapping counters cannot be summed into one drain proof.


## 2026-11-12: original producer identity survives partial reruns

- Successful Actions jobs retain their outputs when only failed jobs rerun. The producer attempt can differ from the publisher attempt, so provenance must use the former.
- Artifact API metadata binds the event commit, which can differ from the checked-out candidate source. Validate both identities and the complete sealed file inventory.
- A retained old version needs a latest-version preflight before publishing. Ordinary workflow serialization alone does not cover a delayed publisher rerun.


## 2026-11-12: qualification boundaries

- A paginated first page cannot prove version absence. Complete catalogue summaries require version-read permission, not just catalogue read access.
- `require` prevents plaintext fallback but does not generally authenticate server identity. CA verification uses existing driver settings; a private-key mount needs its own restrictive permissions.

## 2026-11-13

The material endpoint serves logs and outputs, so authorization must select a permission from material kind before checking IAM. Regenerate the server schema when its OpenAPI description changes; the embedded compressed schema produces a large generated-only diff.

## Native pipeline source export

Keep the released application source and its public SDK contracts aligned; preserve existing compatibility exports.

## 2026-11-25: Pipeline RC documentation

Put availability guidance at feature entry points and keep operational limits explicit.
Customer guidance must avoid internal experiment history and private environment details.
For generated documentation, preserve notices in the source templates while retaining
dynamic schemas, examples and imports.

## 2026-11-25: HTTP integration security and identity contracts

Public HTTP integration tests must track deliberate shared security policies
and additive response identities. Preserve detailed business-error checks and
full structural comparisons; do not ignore fields or expose validator internals.

### PostgreSQL package execution budget

An aggregate package deadline can expire while the current test remains healthy.
Compare completed-test progress and remaining package time before changing
application timing; measure the unfiltered suite against a real database.


## 2026-11-25: Forward pipeline release candidate

A public candidate identity is immutable even if a source gate fails before artifact publication. Correct test contracts in a forward candidate while keeping the earlier tag and its evidence.

## 2026-12-01: Environment custody hand-over

`TestPluginPipelineMigrationHistories` pins the latest schema version; a new
migration must advance it. Plugin dispatches carry no admission epoch, so any
check that must start "after" an event needs an explicit record of the
dispatches before it.

## 2026-12-02: A lock test must let the holder write

`TestEnvironmentCustodyHandoffWaitsForTheAdmissionLock` held the lock but wrote nothing, so it passed even with the busy check before the lock. Hold a real writer inside the lock (here by holding the provider lifecycle row it takes next) and assert on what it wrote.

## 2026-12-02: Licence trust per plugin ID

- The plugin registry deep-copies installations with a JSON round trip
  (`detached`), which drops `json:"-"` fields. Test such fields through the
  registry, not with hand-built installations.
- `selectKey` stops at the first issuer with a matching ID that does not
  authorize the plugin, so merged per-plugin trusts fail closed for grants.
  Revocations carry no plugin, which is where per-plugin trust matters.
- The fixture58 migration history runs today's model code on schema 58; a
  fixture there must not touch tables a later migration extends.
- Decisions verify stored grants again but only look up revocation rows, so
  any trust that may write revocation state must already be proven.
- The session scratchpad is shared with other agents: a helper there can be
  replaced under you. Keep tools in a directory of your own and check their
  hash before use; a replaced mutation helper left mutations in the tree.
- Base64 rounds up to whole 3-byte groups, so an OpenAPI `maxLength` on a
  `format: byte` field admits up to 2 bytes more than the decoded limit.
- The request validator of the echo server reads the body before route
  middleware; only `e.Pre` limits a body before it is decoded.
- gofmt turns `''` in doc comments into a typographic quote. A column CHECK on
  two columns becomes `<table>_check`; name it.

## 2026-12-02: Job Runner retirement

- `refresh_runner`'s dry run is `?dry_run=true`; `?dryRun=true` is ignored and
  writes. The design and some notes spell it `dryRun`.
- Reading in a second transaction while holding one (`ReadInstallationMaintenance`
  inside a request transaction) can exhaust the pool; add a Databaser method with
  `optionalTx` instead. `MockServer` then needs an `AnyTimes` stub for it.
- The Data Plane calls `refresh_runner` from `compileDeployment` and from
  `requestedPipelineRunner` and keeps its earlier copy of the Environment, so a
  change refresh_runner makes beyond `runner_id` (adoption makes it Native-first)
  is invisible to that same request.
- The session scratchpad is shared between agents: keep backups and helper
  files in a directory of your own (`mktemp -d`), and check `git status` and
  `git diff` for leftover mutations before every commit.
- The compose stack of `make test-integration-postgres` pins Data Plane v2.0.0,
  which does not serve `/internal/installation-maintenance`. With the mirror
  loop running without the plugin host, Core logged a failure every 2 seconds
  there, as it would through every upgrade with mixed versions; the mirror now
  logs only when it starts failing and when it recovers.
- Two Control Plane worktrees share the compose project name
  `integration-tests`. Check the containers' `com.docker.compose.project.working_dir`
  label before `make clean`, whose `--remove-orphans` would also remove a
  foreign stack.

## 2026-12-02: Job Runner retirement review fixes

- A refusal that keeps a state reachable (adoption) must not also block the
  repair of another state (moving an Environment back to the Runner that wrote
  its state head). Check every refusal against the ways out of the states it
  touches, not only against the state it protects.
- A mirror of a one-way setting must accept the setting at a revision it
  already holds; strict equality at an unchanged revision wedges it after a
  schema round trip or a mixed-version upgrade.
- `opt.Opt.Must` panics when unset; guard switch cases that compare it with
  `IsSet()` first.

## 2026-12-03: Plugin backends trust only the plugin CA

- Before narrowing trust for one client, list every user of the shared
  client: `gateway.Client` also carried the Data Plane port, which would have
  inherited a rule meant for plugin backends.
- A rule that makes a configured value exclusive turns "empty means unset"
  into a silent off switch. Check how the chart sets the value: a required
  Secret makes an empty placeholder likely.
- Inject the platform root pool instead of using `SSL_CERT_FILE`, and assert
  the chosen pool with `CertPool.Equal` as well as with a real TLS handshake:
  the handshake alone misses a merge with the real system pool.
- `#nosec` and lint findings show up when code moves out of `main`; run the
  pinned golangci-lint (v2.14.0, not the 2.11.4 binary in scratch) after a
  refactor commit, before building on it. History cannot be rewritten here,
  so a late lint fix leaves red intermediate commits.
- Helm renders `null` for a subchart config key literally into the
  ConfigMap; tell operators to set `""` to clear a chart-set variable.


## 2026-12-04: Final RC maintenance, Codex

New worktrees need make generate before API tests because baseline mocks are ignored. Native PostgreSQL16 on a private Unix socket avoids train-stack ports. Use the CI-pinned golangci-lint2.11.4 and GOTOOLCHAIN=go1.26.11 together; an unpinned Go1.27 stdlib crashes the older linter.

Exact CI linter for this repository: golangci-lint 2.14.0. Read each workflow independently; CP and DP use different versions. Do not run golangci-lint processes concurrently, its global lock is shared across worktrees.


## 2026-12-04: Native Runner retry contract

- Runner registration validates the merged configuration, so the new retry rule must distinguish actual catalogue changes from unrelated PATCHes.

## 2026-12-04: Plugin host transport verification

- The protocol harness leaves Gateway.Client nil by design. Production initialization sets the transport before serving; the Plugin Manager already requires a client.

- A positive request plus a zero-handler check after changing only the serving CA distinguishes transport wiring failures from application refusals.
