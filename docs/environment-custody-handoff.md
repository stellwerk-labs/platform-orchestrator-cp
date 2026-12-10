# Environment custody hand-over

A custody hand-over moves an existing Environment from its current Runner,
typically a job Runner, to one Native Runner registration on the same state
configuration. Without it, the Native admission checks refuse such an
Environment for good: they demand one unbroken Native chain since the first
admission, and job-Runner history cannot be verified as one.

## Authority

`PUT /orgs/{orgId}/environment-custody-handoffs/{handoffId}` accepts only the
Data Plane's admission identity, exactly like the
[admission guards](environment-admission-guards.md). The Data Plane prepares
the hand-over under its own Environment lock and then asks Core to commit it.
Core rechecks that the acting user named in `actor_id` holds `runner_write` on
the organization; the system user is never an acceptable actor. Repeating an
identical request returns the stored record with `replayed: true` and without
that recheck, so the Data Plane can always learn the outcome of a hand-over it
could not confirm. Core's record is the truth both sides recover from.

## Preconditions and refusals

Core checks in one transaction, under the Environment admission lock, and
refuses with `409` and the code of the first failed precondition:

| Code | Precondition |
| --- | --- |
| `already_handed_over_differently` | The Environment and the hand-over ID have no other hand-over. |
| `environment_not_active` | The Environment is active, or its deletion failed (`delete_failed`). |
| `environment_already_native_first` | The Environment is not yet Native-first. |
| `environment_busy` | No ordinary Deployment admission is unresolved. |
| `plugin_operation_open` | No plugin Deployment dispatch is unresolved. |
| `current_runner_differs` | `from_runner_uuid` is the Environment's current Runner. |
| `rules_do_not_select_target` | The Runner rules select exactly the target Native Runner. |
| `target_not_qualified` | `native_target` passes the check the next Native admission runs. |
| `state_configuration_differs` | The current Runner's state configuration digest equals the target's. |

With `dry_run: true` every check runs and nothing is written.

## Effect

Core advances the Environment admission epoch, stores the record, assigns the
target Runner, makes the Environment Native-first and emits
`environment.updated`. `provider_state_required` stays. The Native admission
checks then start at the record:

- custody anchors on the record's Native target, not the first admission;
- admission history considers only admissions after the record's epoch, and
  the first Native admission needs no known-empty state;
- plugin history skips the dispatches that were settled at the hand-over,
  which the record lists because dispatches carry no admission epoch.

An Environment has at most one hand-over and there is no hand-back. The record
outlives the Environment, and schema 66 refuses a downgrade while any record
exists.

## Refreshing the Runner

`POST /orgs/{orgId}/projects/{projectId}/envs/{envId}/actions/refresh_runner`
assigns the Runner the rules select. The Data Plane calls it when an
Environment without a Runner deploys. For an Environment that is not
Native-first and whose rules select a Native Runner, it does not:

- An Environment that has a Runner keeps it, and the refresh answers `409`
  with the hand-over command (`octl environments hand-over-runner`). Assigned
  the agent without a hand-over, the Environment could neither deploy nor be
  handed over.
- An Environment that never had a Runner adopts the Native Runner: it becomes
  Native-first on it as if it were created now, and its provider state counts
  as known empty. The Data Plane compiles a Deployment only after the
  Environment has a Runner, and no writer removes one, so nothing can have run
  there. Should Core hold a record that requires its state all the same, an
  admission not sealed absent or a plugin Deployment dispatch settled with an
  effect, the adoption is refused. An open dispatch does not count: Core
  records a plugin Deployment's dispatch before the Data Plane assigns the
  Runner.

`?dry_run=true` answers the same without writing. Rules that tie a job Runner
and a Native Runner at the same specificity are ambiguous and refused.

## Retiring job Runners

An installation operator retires job Runners, every Runner type except
`native-agent`, once and for good in the Data Plane's deployment settings
(`job_runners_retired` on `/platform-settings/deployments`). The Data Plane
refuses every new Deployment on a job Runner from then on. Core mirrors the
setting with the maintenance revision from `/internal/installation-maintenance`
every 2 seconds, with or without the plugin host, and a Data Plane that does
not send the field reads as not retired. The retirement is one-way, so Core
also takes it at a revision it already holds. The mirror can lag only on the
permissive side; the Data Plane stays the authority.

Once the mirror says retired, Core refuses with `409` and code
`job_runner_retired`:

- registering a Runner of any type but `native-agent`;
- `refresh_runner` when the rules select a job Runner for an Environment
  without a Runner, which is what the Data Plane meets when such an
  Environment deploys; it would no longer adopt its Native Runner;
- changing a job Runner's state storage configuration: the hand-over compares
  its current value with the Native Runner's, so after the switch an edit could
  only make that check pass while the agent starts from empty state. Register
  a Native Runner with the configuration the state is in instead.

An Environment that has a Runner may still be refreshed onto another job
Runner, since the Data Plane refuses every Deployment on one. Other updates,
deleting Runners and Runner rules stay allowed; deleting the job Runners is the
last step. The hand-over keeps working after the switch, also for an
Environment whose deletion failed.

When the Data Plane refuses a hand-over with `current_runner_differs`, another
Runner than the current one wrote the Environment's state head, for example
after a refresh moved it from one job Runner to another or onto the agent
without a hand-over. Point the Runner rules at the Runner of the Deployment the
blocker names, refresh the Runner, point the rules at the Native Runner again
and hand over. This works after the switch as well.

`GET /platform-settings/job-runners` previews what the retirement leaves. It
requires `platform_settings_read` and lists, for each organization, its job
Runners with the number of Environments assigned to each, and every
Environment that is not Native-first: without a Runner (`runner_id: null`) it
adopts its Native Runner on its next deploy, with one it needs a hand-over. The
checks for a single Environment stay the hand-over's dry run and
`refresh_runner?dry_run=true`. See `openapi/installation-maintenance.yaml`.

## Upgrade notes

- An Environment that never had a Runner, whose rules at the top specificity
  select both a job Runner and a Native Runner, used to get the job Runner
  whose ID sorts first on its first deploy. `refresh_runner`, and with it that
  deploy, now refuses such rules as ambiguous, as creating an Environment
  already did. Make the rules select one Runner.
- An Environment that an earlier refresh assigned the Native Runner without a
  hand-over cannot deploy. Hand it over; if the Data Plane answers
  `current_runner_differs`, follow the remedy above.
