# Stellwerk Platform Orchestrator Control Plane

The control-plane service for the Stellwerk Platform Orchestrator. It manages
organization configuration, including projects, environments, module
definitions, rules, and providers.

## Deployment Pipelines availability (RC)

Deployment Pipelines are an RC feature in [v4.2.0-rc.2](docs/releases/v4.2.0-rc.2.md),
part of the coordinated Pipeline release candidate. The current stable release
from `main` does not include Pipelines. Use the matching RC services and clients
when following Pipeline documentation.

Upgrading alone does not activate Native execution or change existing deployment
behavior. On an explicitly enabled Pipeline installation, the built-in **Apply**
default runs Apply directly, with no additional Plan, approval, pre-deployment or
post-deployment steps. Planning remains an explicit action or part of a selected
recipe. Publishing a recipe alone does not change any default; an authorized
operator must select it or update deployment-use policy.

## Development

Requirements:

- Go at the version declared in `go.mod`
- Docker with BuildKit and Docker Compose
- [yq](https://github.com/mikefarah/yq)
- [score-compose](https://docs.score.dev/docs/score-implementation/score-compose/)
- [golangci-lint](https://golangci-lint.run/)

Go dependencies use public Stellwerk module paths. No GitHub personal access
token or private module configuration is supported. A local Go workspace may be
used while developing coordinated changes across these repositories.

Run the local checks with:

```shell
make install
make generate
make test-unit
go vet ./...
make lint
```

Run the integration suite and the PostgreSQL-backed package tests with:

```shell
make test-integration
make test-integration-postgres
make clean
```

The integration environment uses public Stellwerk images from
`ghcr.io/stellwerk-labs` and is generated with Score Compose.

To build only the control-plane image:

```shell
docker build -t platform-orchestrator-cp:local .
```

See `make help` for the complete target list.

## Configuration

Configuration is read from environment variables. See
[`internal/config/config.go`](./internal/config/config.go) for the complete
schema and [`.env.template`](./.env.template) for a local template. Keep real
credentials in an ignored `.env` file or an external secret store.

Control-plane events are published to the NATS JetStream `PO_EVENTS` stream.
Production credentials need publish permission for `io.platform-orchestrator.>`
and do not require stream-administration permission. Stream bootstrap is off by
default. `NATS_BOOTSTRAP_STREAMS=true` is intended only for local development
and creates the control-plane event stream, not runner or dead-letter streams.

## API

See [`openapi/spec.yaml`](./openapi/spec.yaml) for the API definition.
Additional operational endpoints are:

| Method | Path | Purpose |
| --- | --- | --- |
| `GET` | `/alive` | Liveness probe |
| `GET` | `/health` | Readiness probe |

## Releases

Pushes to `main` run generation, unit tests, vet, lint, integration tests, and
semantic release. A successful release publishes the multi-platform image as
`ghcr.io/stellwerk-labs/platform-orchestrator-cp:<version>`.

## Compatibility Identifiers

The repository and package ownership is Stellwerk, but the following
`platform-orchestrator` identifiers are intentionally retained because they are
runtime or API contracts rather than GitHub ownership:

- service, workload, executable, environment-variable, and Kubernetes names
  such as `platform-orchestrator-cp`, `platform-orchestrator-dp`, and
  `platform-orchestrator-iam`
- event types in the `io.platform-orchestrator.*` namespace
- persisted Vault paths under `/platform-orchestrator/`
- existing OIDC issuer and discovery settings

Changing these values requires a coordinated compatibility migration across
deployed services and stored data. This OSS ownership migration does not change
them.

## License

Licensed under the [European Union Public Licence 1.2](./LICENSE).


## Installation maintenance

The Data Plane owns the human-writable maintenance policy. Core mirrors its
monotonic revision and fences plugin effects inside their committing transaction.
`GET /platform-settings/maintenance-status` requires `platform_settings_read` and
checks remaining Runner/admission/dispatch work and each served plugin's pause
report before returning `ready`. A Manager revision change during that inspection
invalidates the proof. Counts overlap and must not be summed.

Maintenance permits normal package registration, upgrade staging and activation
so existing installations can be upgraded without resuming business work. All
other Manager mutations remain paused. Activation still requires the exact
installation UUID, target package digest and migration generation; upgrading a
disabled installation keeps it disabled. An upgraded runtime may report its
pause state only after activation switches the served package.

Installed plugin service principals can read `GET /plugins/{pluginId}/maintenance`.
The plugin persists the policy in its shared database, pauses new work, and serves
its exact installation/package identity, applied revision and unresolved/parked
counts at `GET /v1/maintenance`. Missing or incompatible reports prevent readiness.
The typed boundary is documented in `openapi/installation-maintenance.yaml`.

The same mirror carries the Data Plane's one-way job Runner retirement. Core
refuses to register or assign job Runners once it is set, and
`GET /platform-settings/job-runners` (`platform_settings_read`) lists what is
left to hand over; see `docs/environment-custody-handoff.md`.

## PostgreSQL transport security

Set `DATABASE_SSLMODE=require` to require an encrypted PostgreSQL connection.
The default remains `disable` for compatibility.
The driver also accepts `allow`, `prefer`, `verify-ca` and `verify-full`; `allow` and `prefer` permit plaintext fallback.
`require` does not generally authenticate the server identity.
Use `verify-full` and `PGSSLROOTCERT` for certificate and hostname verification.
Invalid modes fail during database initialization, before the API starts.
These are startup settings, so restart the component after changing them.
See the [database TLS guide](https://docs.stellwerk.dev/platform-orchestrator/docs/configure/database-tls/) for Helm examples and certificate handling.

## Maintenance levels

The policy field `maintenance` is `off`, `drain` or `pause`. Both maintenance
levels return `enabled: true` for older clients. A legacy `enabled: true` write
still selects `pause`.

In `drain`, Core refuses new operation preparation and first activation with a
final `409 plugin_operation_conflict`. Existing receipt replays and active,
suspended or released operations can still reconcile, resume and roll back.
Module effects require an active fenced grant. Drift scheduling and remediation
remain paused. Ordinary users and customer CI cannot create new Deployments.

Drain readiness additionally requires no active or suspended grant and no parked
plugin work, including paused and rolling-back Rollouts. The status exposes
`maintenance`, `drain_supported` and per-plugin `open_operations`. A plugin that
declares `operation.activate` must echo the level; an old or unverifiable plugin
prevents drain readiness and disables the Console's drain action.

Upgrade DP and Core first, then the Rollouts plugin, then Console. An old plugin
sees `enabled: true` and pauses. Use `pause` until all operation plugins support
drain. The upgrade into this feature still requires finishing or cancelling
Rollouts before enabling legacy maintenance. During subsequent upgrades, select
`drain`, settle open Rollouts, wait for Ready, upgrade, verify a dry run, and
select `off`. A plan-only Deployment creates new work and is refused during
maintenance. Switching to `pause` mid-wave freezes Rollout progression.
