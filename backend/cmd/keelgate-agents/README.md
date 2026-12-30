# keelgate-agents

The agent control plane: agent types, runs, sessions, the scheduler and the scaler. It runs every agent workload as a
container on one host through the Docker Engine API (Docker Engine, Docker Desktop and rootless Podman all serve it).
The driver is `internal/agents/dockerruntime`.

## Engine access: the socket proxy

keelgate-agents holds the power to create containers, so it is the only service that reaches the engine, and it reaches it
through a socket proxy that allows the calls the driver makes and nothing else. No workload container,
and not the enforcement proxy, mounts the engine socket. Set `runtime.host` to the proxy's address
(`tcp://docker-socket-proxy:2375`); the proxy alone mounts the engine socket, read-only where the engine allows it.

The driver makes these calls, and no others:

| Area | Calls |
| --- | --- |
| Engine | `GET /_ping`, `GET /version`, `GET /info` |
| Images | `GET /images/{name}/json`, `POST /images/create` (a pull, only for an image the engine does not hold) |
| Containers | `GET /containers/json`, `POST /containers/create`, `GET /containers/{id}/json`, `POST /containers/{id}/start`, `POST /containers/{id}/stop`, `POST /containers/{id}/update`, `POST /containers/{id}/wait`, `GET /containers/{id}/logs`, `DELETE /containers/{id}` |
| Networks | `GET /networks`, `GET /networks/{id}`, `POST /networks/create`, `POST /networks/{id}/connect`, `DELETE /networks/{id}` |
| Volumes | `GET /volumes`, `POST /volumes/create`, `DELETE /volumes/{name}` |

Not allowed: exec, attach, build, commit, copy to or from a container, image push or removal, swarm, secrets, configs,
plugins, events, `system df`, and every call on a network or container the driver did not create is still reachable,
because the proxy sees paths and not names. Keep the proxy on the control network only, with no published port.

With [Tecnativa's docker-socket-proxy](https://github.com/Tecnativa/docker-socket-proxy) the allowlist is:

```yaml
docker-socket-proxy:
  image: tecnativa/docker-socket-proxy
  environment:
    PING: 1        # always on
    VERSION: 1
    INFO: 1
    IMAGES: 1
    CONTAINERS: 1
    NETWORKS: 1
    VOLUMES: 1
    POST: 1        # create, start, stop, update, wait, connect
    DELETE: 1      # remove a container, a network or a volume
    EXEC: 0
    BUILD: 0
    COMMIT: 0
    SERVICES: 0
    SWARM: 0
    SECRETS: 0
    CONFIGS: 0
    PLUGINS: 0
    SYSTEM: 0
    AUTH: 0
    TASKS: 0
    NODES: 0
    DISTRIBUTION: 0
  volumes:
    - /var/run/docker.sock:/var/run/docker.sock:ro
  networks: [keelgate-control]   # no published port
```

A path proxy cannot read a request body. Its allowlist therefore lets a compromised keelgate-agents ask for a privileged
container, a host bind mount or the host network, none of which the driver ever sets. Treat the engine as reachable by
keelgate-agents and contain the consequence instead: run the engine rootless (rootless Docker or rootless Podman), which
puts a flaw in the controller in an unprivileged user namespace rather than in root on the host. A body-aware proxy that
rejects `Privileged`, `Binds`, `NetworkMode: host`, `PidMode`, `CapAdd` beyond the driver's own and devices is a stronger
fit when the engine must run as root, and the driver's calls above are the whole list it needs to allow.

## Startup

At startup keelgate-agents connects to the engine and runs the preflight
(`dockerruntime.Driver.Preflight`, ADR Decision 9). It refuses to start, with a message that names the capability and the
fix, when the engine lacks one of:

- `engine-api-version`: the Docker API 1.45 or later, which volume subpaths need (Docker Engine 25, Podman 5).
- `cgroup-v2`: cgroup v2, for the memory reservation update.
- `rootless-cgroup-controllers`: for a rootless engine, the `memory` and `pids` controllers delegated to the user.
- `internal-network-static-address`: an `internal: true` network on which a container gets a requested static address.
- `memory-reservation-update`: a running container's memory reservation can change in place.
- `landlock`: a throwaway container can create a Landlock ruleset (`keelgate-agents landlock-probe` in
  `runtime.preflight.image`; in this process when the image is empty).
- `no-external-dns`: a container on an internal network cannot resolve a public name. If it can, set the tenant containers'
  resolver to the proxy's stub, which answers only the registered aliases.

`runtime.preflight.skip` names checks to skip for an engine that cannot do one of them. Skipping weakens a guarantee, so
read the ADR before using it.

Then it reconciles the registry with the engine: an instance whose container is gone is marked lost, a labelled container
or volume the registry does not know is removed, and each tenant's pool is topped up.

## What the runtime creates

| Object | Name | Notes |
| --- | --- | --- |
| Tenant network | `<runtime.tenantNetworkPrefix><tenant>` | `internal: true`, a `/runtime.subnetBits` subnet from `runtime.subnetPool`. keelgate-agents and the proxy attach at `.2` and `.3`; instances take `.10` and up |
| Tenant network table | `runtime.tenantNetworksPath` | `{"networks":[{"tenant","subnet"}]}`, rewritten whenever a tenant network is created or found, and at startup. The proxy reads it to tie a source address to a tenant |
| Tenant CA | `<runtime.tenantCADir>/<tenant>.ca.crt` and `.ca.key` | created with the tenant's network when missing; the proxy signs with it, and a sandbox mounts its own `.ca.crt` by subpath, never the volume's root, which holds the keys |
| Pool and agent container | `kg-i-<key>` | hardened baseline below; one per instance, hosts every run placed on it |
| Workspace volume | `kg-ws-<key>` | mounted at `/workspaces`; holds the folders of the runs on that container; removed with it |
| Sandbox container | `sandbox-<run>` | mounts the host instance's workspace volume by subpath, scoped to the run |
| Sandbox volume | `kg-sbx-<run>` | the sandbox's HOME, caches and installs; removed with the sandbox |
| Software volume | `kg-software-<name>-<version>-<image id>` | one tool of the catalogue, mounted read-only by every sandbox that selects it; removed after 14 days without use |

Hardening baseline of every container: a non-root user (`agents.sessionManager.user`), the engine's default seccomp
profile, `no-new-privileges`, every capability dropped (which includes `NET_RAW` and `NET_ADMIN`, so a container can neither
forge a source address nor rewrite its interface), a read-only root filesystem with tmpfs mounts for `/tmp` and the home
directory, memory and process limits, and no engine socket. The images must own `/workspaces` as that user, so a new
workspace volume starts writable by it.

The engine keeps 20 MB of the log of an agent or sandbox container and 10 MB of a service's, in two files, when its default
log driver is `json-file` or `local`. With another driver the logs go where that one sends them.

### What is deleted while the service runs

**The folders of an ended run.** A run has up to four on its workspace volume: `<run>`, `.tmp/<run>`, `.runlocal/<run>` and
`.runconfig/<run>`. Once a minute keelgate-agents asks each agent container which runs left folders there, and has it
delete those of a run that meets all of this:

- its row says that it ended (`completed`, `failed`, `budget_exhausted` or `terminated`), which nothing takes back. A run
  that waits, starts, has its check run first, works or is idle keeps them, and so does one without a row;
- no container on the host, running or stopped, carries its id: no sandbox, service or helper;
- the agent container has no session for it and has reported its end, which it checks itself when it is asked to delete.

When one of these cannot be found out, nothing goes until the next pass. Deleting that is cut short is taken up again, since
what is left on the volume is what is asked for.

**A software volume that no container has mounted for 14 days.** `unused_tool_volumes` holds since when each is unused, so a
restart does not start the time again. A sandbox that needs the volume takes its row away first. The sweep, every 5 minutes at
most, holds the row while it removes the volume, so a volume is never removed under a sandbox that starts, also with two
processes. The next sandbox that needs a removed one fills it again from its image.

## How long the messages and events of a run are kept

For good, unless the install says otherwise. With a number of days in the platform setting `run_record_days`, the messages
(`run_messages`) and events (`run_events`) of a run are deleted that many days after it ended. The setting is on the page
Platform settings, or `runRecords.keptDays` in a file, which wins over the console: 7 to 3650 days, or 0 for good.

**What stays**: the row of the run with its first message, its summary and what started it, what it cost
(`inference_usage`), its grades, the memories it proposed, and its events of the types `run_state` and `run_error`. A Grader
grades a run again from the copy of the run it stored with the first grade (`grade_states`), which stays too.

**What waits.** A run that has not ended keeps its record whatever its age. An ended one keeps it while something unfinished
reads it:

- a grade, a regrade or a recompute that is queued,
- the folder of an eval case that the run prepares, or the check of its result in a comparison,
- the second attempt of a trigger's delivery after the run was lost,
- a memory it proposed that waits for a person, 30 days at most.

**Without its record a run says so.** The API gives `record_deleted_at` and `record_kept_days` with the run and with
`GET /api/v1/runs/{id}/events`, whose stream starts with a `record_deleted` event. What read the record:

| Reader | Without the record |
| --- | --- |
| The run's page, `runs.events` and `runs.event_get` of the management MCP server | say when it was deleted, and show the state changes and errors that are left |
| The time of a ticket, why runs failed, the nightly tidying | work as before, from `run_state` and `run_error` |
| Run again | works from the first message. When that tagged something, such as a repository, it is refused and says why, since what was tagged is not known any more |
| The second attempt of a delivery | is refused: whether the run got another message is not known |
| A run tagged in a message | the agent is told that its messages and events were deleted |
| Save as case | is not offered. A case that was made from the run holds its own copy of the message |
| A grade without a stored copy of the run | is not made, as it would grade a run that did nothing |

**The sweep** runs at the start and every hour, in every process, and one of them deletes at a time. A batch is one
transaction of at most 50 runs, and ends after the run that brings it to 5000 rows. A run's rows go together with its mark,
so a stop leaves a run whole or done. Each batch reads the setting and holds it until it commits: nothing more is deleted
once a change was saved. A setting that cannot be read, or is out of bounds, deletes nothing and is logged as an error.
Postgres uses the freed space for new rows, but the files on the disk do not get smaller by themselves.

## Placement and the host memory budget

`agents.scheduling.hostMemoryBudget` is the sum of the hard memory limits the runtime may hold, or `auto` for the
engine's memory less 2 GiB and at least half of it. The driver refuses a
container that would go past it (a sandbox reports `sandbox_unschedulable`; a pending run fails after
`agents.scheduling.startBudgetSecs`). A warm instance keeps its hard limit and drops its memory reservation to
`agents.sessionManager.warmReservation`; a cold agent's instances are stopped and removed with their volumes.

When the budget refuses a sandbox, or the instance of a run whose agent has none, and the idle pool cannot cover it, the
scaler lets agents with no run go cold before `agents.scheduling.coldAfterSecs`: the longest idle first, only as many as
needed, and none within 1 minute of their last run. While a request waits, the pool creates no spare instance. With
`coldAfterSecs: 0` or `minReplicas` above 1 no agent goes cold early.

### What a queued run waits for

`GET /api/v1/runs/queue` lists the queued runs the caller may read, in line, and what each waits for. It holds at most
200 of them, `run_id` picks some, and `total` counts all:

| `reason` | The run waits for |
| --- | --- |
| `memory` | host memory: `needed_bytes`, `free_bytes`, and in `held_by` the agents that hold the rest |
| `agent_limit` | its agent, which has `running` of `limit` runs at work |
| `agent_full` | room in its agent's containers |
| `container` | a container for its agent to start |
| `agent_setup` | its agent, which is still being set up |
| `retry` | the next try at `retry_at`, after `failures` failed ones |
| `paused` | the end of a pause of new runs at `pause_ends_at`, for `pause_reason` |
| `turn` | nothing but the runs before it |

An attempt that gives a run back to the queue stores what it found in `runs.wait_for`, in the same update. The limit of an
agent, the places and what holds memory are counted when the queue is read. `held_by_others` and `others_ahead` stand for
work the caller may not see. They never carry a name or a number.

A run stands in line from its creation (`created_at`), or from `line_at` once a move changed its place. `place` counts the tenant's runs that wait for the same. A run leaves memory for
those ahead of it that need no more than it does, so runs of one size start in line. One that needs less may start before a
larger one for 5 minutes. An agent's free places go to its first runs in line.

`POST /api/v1/runs/{id}/front` moves a queued run to the front of the tenant's line. It needs `agents:runs:write`, the scope
that stops every run of the tenant, and only a person may do it. The tenant's runs exchange their places and take no new
ones, so a run of another tenant keeps as many runs before it as it had. A run that three moved runs have passed
(`times_passed`) is not passed again: the next one goes behind it. Each move is recorded as `agents.run.moved`.

### A pause of new runs

While the row in `run_pause` (written by identity) has its end ahead, no queued run is claimed. The query reads it with the
clock of the database, so a pause holds over a restart, counts for every process and ends by itself. A run that was claimed
before goes on, and so does everything of a run at work, a new container for it included. The start and provisioning budgets
of a run count from the end of the last pause.

## What a run was started with

`runs.agent_config` holds the digest of the configuration a run started with, and `agent_configs` what is behind it, stored
once for each digest. A run from before that table has a digest alone (`kept: false`).

`GET /api/v1/runs/{id}/configuration` returns it with what changed after the version before. The caller must be able to read
the agent too, since the instructions are the agent's. `GET /api/v1/agent-types/{id}/configurations` lists the versions of an
agent, 20 at most.

`POST /api/v1/agent-types/{id}/configurations/{digest}/restore` gives the agent the instructions, the model, the effort and
the harness of a version of its own. It is an edit with the checks of any other. It leaves scopes, connectors, hosts, skills
and environments alone, because an earlier version may have had rights that were taken away since, and names the ones that
differ in `not_restored`. An agent of a file or a repository is refused as for any edit.

## Memories

A memory is a note of at most 500 characters that later runs start with. It belongs to one agent or to one repository
(`host/owner/name`). Only repositories on the host of `github.webURL` have notes, since runs know no others: a name without a
host is one there, and a note for another host is refused. One that was written before can be read and retired. `memories`
holds its state, `memory_versions` a row for each edit of its text, and `run_memories` which run got which version. What a run
says about a note counts for the version that it read last. Nothing is deleted.

At its start a run gets the notes in use of its agent, then those of the repositories it knows from its start and whose
contents its agent may read through a connection: 10 at most, and 5,000 characters. A run of an agent that works with a
person's access gets none of a repository. The notes of repositories take 3 of the places first, and 1,500 of the characters,
so an agent with many notes of its own does not keep them all out. The list of an agent or a repository marks a note in use
that no run starts with (`left_out`). A run finds it with `recall`. They stand at the end of its instructions, which every
harness keeps whole when it sums up the old messages of a long run. The block says that they are notes and give no right.
A run whose notes cannot be read starts without them. A start tried again gives the notes of its first try.

| `state` | Reaches runs |
| --- | --- |
| `proposed` | no. It waits for a person for 30 days (`waits_until`), then it is `undecided` |
| `active` | yes, until `expires_at`: 90 days after a run wrote it or a person last vouched for it, or as long as it had left when that is more, 180 at most |
| `retired`, `rejected` | no |

Each run has the tools `recall`, `remember` and `memory_feedback`. `remember` writes one note for each run, and never for a
delegated agent. The platform sets where it comes from (`trust`), and that decides whether anybody has to approve it:

| `trust` | The run | Its note |
| --- | --- | --- |
| `agent` | somebody of the tenant caused it, a schedule, or somebody whom the sender restriction of its trigger let in | in use at once |
| `outside` | any other, and one that such a person spoke to while it worked | `proposed` |

A run handed on by an agent takes the trust of the run before it that none handed on, and is `outside` when a message from
outside reached a run on the way, or the messages of one were deleted. An account counts as somebody of the tenant when the
person linked it under Profile, or when its email is theirs. A trust of `agent` says who caused the run and not what the run
read: a run that a colleague started on a stranger's issue may write down what that issue says. Its notes give no right, and
the block tells the agent that one may be wrong. An install where that is not enough keeps such issues from its agents.

Nobody looks at the notes of runs, so they leave by themselves (`decided_by`):

- `room`: an agent or a repository has 40 notes in use at most. A new one of a run takes the place of the weakest one of a
  run, which is the oldest that helped no run, or else the oldest. One that a person wrote, accepted or changed is never taken.
- `wrong`: more runs called it wrong than helpful with `memory_feedback`. Runs that are `outside` do not count.

A note in the words of one that a person rejected or retired, or that runs called wrong, in the last 90 days is refused, and
the run is told so. A person may still write or restore it. Through the API only a person may write, accept or retire a note,
whatever the scopes of an agent are. A note of an agent follows the right
to read or change that agent, and a note of a repository takes `agents:memories:read` or `:write`.

A proposal that nobody decided within 30 days stays in the list of its agent or repository, the latest 100 of them, and on
the page of its run. A person can reject it and no longer accept it (409 `memory_undecided`). It counts for nothing else: not
as waiting, not against the 20 proposals that may wait for one owner, and its words can be proposed again.

`GET /api/v1/memories/waiting` lists the agents and repositories with proposals that wait, the one that waits longest first,
each with how many, since when (`oldest_at`) and whether the caller may decide on them (`can_decide`). It needs no scope of
its own. A row takes the right that its owner's list takes, and an owner that the caller may not read is in no row and no
figure. The list holds 100 owners at most. `total` counts all that the caller may read, and `to_decide` the proposals that the
caller may decide on.

### The nightly tidying

`memory_dream_settings` turns it on for a tenant, and it is off without a row. From its hour on, for six hours, and only while
no run waits for its start, it takes the agents and repositories whose notes changed or were called wrong since it last looked
at them, and the agents of which three runs or more ended with an error in a week. Those it looked at longest ago come first,
so one that a night did not reach is among the first of the next. The notes of a deleted agent are left alone. For each it
makes one chat completion without tools: the notes, what runs said about them, those errors, and the suggestions of its own
that people rejected in the last 90 days. It reads no transcript. One whose request fails keeps its place for a later night,
behind the others, and the message of the night names it: a repository by its name, agents by their number. Three failures in
a row, or a refusal by the grant or a budget, end the night as `failed`. Notes that a night did not get through, because the
answer was of no use or suggested more than the night may propose, come back too. After three such nights they wait until
something about them is new.

It proposes and changes nothing. The model answers with changes that the platform checks: `replace` puts one text in place of
notes in use, which retire when a person accepts it, or restores it after a rejection. It is refused when somebody changed or
retired one of them meanwhile. `retire` leaves an advice on a note that a run called wrong, unless somebody changed it
meanwhile, and `add` is a note about a repeated error. A change that names a note the model was not shown, or breaks a rule of
notes, is dropped and counted. A night leaves five proposals at most and ends at its limit in USD. It works as the tenant's
grading principal, whose grant holds the models of Graders, of the tidying and of open comparisons, and nothing else. What it
proposes has the trust `outside` when the model was shown an error, or a report or a proposal of a run that somebody outside
caused.

## Evals

A case is a piece of work that tells whether an agent does it right: a first message, a command that prepares a folder, a
command that passes with exit code 0, and questions for a model, which advise and decide nothing. A comparison runs the cases
with the agent as it works now and with another version: other instructions, another model, effort or harness.

**The folder of a case** is prepared once, in the agent's own sandbox and with its access, and the home folder of that sandbox
is kept (`seal_key`). Each checkout in it is left with a single commit and without its remote: the history may hold the change
that a trial is to find.

A save of a case names the `revision` and `updated_at` that its writer read, and is refused when somebody changed the case
since. `revision` alone rises only with what makes earlier results count no more.

**A trial** is a run of a hidden agent (`agent_types.trial_of`), which may call the models of the comparison and nothing else:
no connector, no MCP tool, no host, also when its environment names some. It starts in a copy of the folder, with an empty
`outbox/` for what it would have sent. It is in no list of agents or runs, takes no message, proposes no memory, and what it
causes starts no trigger, since its events have the depth at which none fires. When its turn ends, the check runs in its
sandbox and the session closes. One trial runs at a time on the install, and only while no other run waits.

Both versions work with the notes that the agent had in use when the comparison began (`eval_trials.memories`), in the
versions of that time: each run starts with those that a run at work would start with and finds the others with `recall`.
A trial knows no repository, so it gets no notes of one. What a trial gets and says counts for no note.

**The rule** (`eval_rule.go`) looks for a version that broke something:

1. A case counts when the present version passes it three times of three. Results of the last seven days are used again for
   the same version, revision of the case, skills, environments and notes in use.
2. The new version runs once, and up to two times more when it fails.
3. When it passes at most once of three, both versions run three times more, in turn.
4. It is `worse` when it passes at most one of those and the present one at least two.

In a simulation of 20 cases that each pass in 80 to 90% of the runs, it blames a version that did not change in 1 to 6% of the
comparisons. It does not see a small loss, so there is no verdict "better", and `no_difference` means that nothing broke in
the cases that count, and that at least half of them do. With fewer the comparison is `unsure`, which a gate on `hold` does
not take.

A comparison ends as `stopped` at its limit in USD, which counts what its runs and its questions cost, also when a model
charged for an answer of no use. It is looked at between two runs, and each run may cost that much by itself, so the last one
can go over it. A run that reaches the agent's own limit for a run (`perRunLimitUSD`) failed. One that the limit of the
comparison or another budget cut, such as that of the tenant, says nothing about its version: the comparison stops with the
reason, and no later one uses that run. A model without a price costs nothing there, and then the number of runs is the bound:
twelve for each case, and up to two more that ended without a result.

**The gate** of an agent is `off`, `warn` or `hold`. With `hold`, an edit in the console or over the API that changes how the
agent works is refused (`untried_version`) until a comparison of exactly that version ended with `no_difference`, or a person
gives a reason, which the event of the update keeps. A file or a repository is not held: whoever merged it decided there. A
person may always go back to a version that the agent worked by before, so that the way back stays open. A change of its
skills or environments alone is not held, and a verdict from before it does not count any more.

Deleting an agent stops its comparison, deletes its hidden agent and takes its cases away.

Only a person begins a comparison or changes a case, since a case runs commands with the agent's access. An agent that works
with a person's access cannot be tried.

## Tickets

`GET /api/v1/runs/tickets?limit=&cursor=` lists the issues and pull requests with runs the caller may read. A ticket is a
link chain that holds one, or a run in no chain that does. `group` gives the order of the list, newest activity first in
each:

| `group` | The ticket |
| --- | --- |
| `waiting` | has a run that waits for a person's reply, and no later event started another run on it |
| `working` | has a run at work or in the queue |
| `resting` | has neither, also when its last run failed |

`run` is the run that says so. The state, the cost and the number of runs are those of the runs the caller may read, and
`others_hidden` says that there are others. `GET /api/v1/runs/{id}/link-chain` of `run.id` lists the runs.

**The stage** is the part of a label after the tenant's prefix, and of several the one set last. The prefix is
`stage_label_prefix` of `PUT /api/v1/agent-defaults`, or `spec.stageLabelPrefix` of the declared tenant, which wins.
Without one no stage is shown. keelgate reads no label from GitHub for this. keelgate-triggers keeps the title and all
labels of an issue or a pull request in `trigger_tickets`, from the deliveries it takes:

- An `issues` or `pull_request` event starts a record, since these events tell every change of a label. A comment or a
  review only corrects one. GitHub's `updated_at` decides which delivery is newer.
- `since` is the time of the event that set the label, and empty when that event was not seen.
- `stage_unknown` says that the labels are not known: no such event came yet, the provider is not GitHub, or the trigger
  source was turned off or removed. Turning a source off forgets the labels it told of.
- A delivery that never arrived cannot be noticed. `heard_at` says when the provider last sent something.
- A record that no run holds goes with the tenant's payload retention.

### Where the time of a ticket went

`GET /api/v1/runs/tickets/{id}/time` splits the time of one ticket, from the creation of its first run to the end of its
last one, or to now while a run is open. It is computed on each read from `runs` and the `run_state` events, so nothing is
stored for it and older runs count too. `id` is the ticket's id in the list.

| Field | The time |
| --- | --- |
| `working_ms` | an agent worked |
| `starting_ms` | a run had its place and was starting |
| `queued_ms` | a run waited for its place, also after a start that failed |
| `unknown_ms` | a run was past its start and left no event that says what it did |
| `open_idle_ms` | a run was open without work. It does not say that a person was expected to reply |
| `between_runs_ms` | the ticket had no run |

They add up to `wall_ms`. Where runs overlap, each moment counts once, for the first line of the table that holds. Under
`agents` each agent's own runs are summed, so agents that worked side by side can have more than `working_ms` together.
`times_worked` is how often an agent was given work: a run and those that run it again after it failed are one time, and a
run that never got to work is none.

`flags` holds what stands out, by two fixed rules: `agent_came_back` for an agent that worked 3 times or more, and
`mostly_between_runs` for more than an hour without a run that is also more than half of `wall_ms`.

Only the runs the caller may read count, `runs` says how many, and `others_hidden` that there are others, so a time between
runs may hold one of those. A terminated run is deleted and is not counted. A read takes the newest 200 runs, and `capped`
says that there are older ones.

## Factories

A factory is a team of agents with the triggers that start them. `GET /api/v1/factories` lists them with their members.

- **Every agent is in one.** An agent that an import holds is in the factory of that import. For any other the row names it,
  as `factory_id`. One that names none, or a factory that is gone, is in **General**, whose id is `general`. General is no
  row: it cannot be renamed or deleted, and the list leaves it out while it holds nothing.
- **A trigger is in the factories of the agents it starts.** When it starts agents of several, each lists it as `shared`.
  Only a trigger that starts no agent, such as one that sends a message, names a factory of its own.
- **A factory can have a repository.** `import` is set then, its name, description and flow come from there, and it changes
  only there. When the repository is disconnected, the factory stays with the same id, its flow and its members, and all of it
  can be changed here.

`factory_id` in the create of an agent names its factory, and in an update moves the agent. Its triggers go with it, and its
runs, memory and grant stay as they are. A move is a change of the agent's row and no new version of it. A factory that is
not there, or that a repository holds, is refused. A new trigger chooses among the agents of one factory. One whose agents
came to be in several goes on working, and may lose candidates and not gain any.

`POST /api/v1/factories` makes one without a repository, which takes the right to write agents of either identity mode, or
`factories:create`. `PATCH` renames it, and `DELETE` deletes it, which is for who manages it. A factory that holds agents is deleted only with `?agents=general`, which lets them go to General. No agent,
trigger or run is deleted with a factory.

### Access

| Scope | Allows |
|---|---|
| `factories:<id>:read` | see the factory with its agents, triggers, deliveries, runs and spend |
| `factories:<id>:run` | the same, start and message its agents, and fire its manual triggers |
| `factories:<id>:triggers:switch` | turn its triggers on and off |
| `factories:<id>:triggers:write` | create, change and delete its triggers, on any source |
| `factories:<id>:agents:delegated:write` | create, change and delete its delegated agents |
| `factories:<id>:agents:autonomous:write` | the same for its autonomous agents |
| `factories:<id>:manage` | its name, repository and people, and deleting it |
| `factories:read`, `factories:run` | see, or see and run, every factory |
| `factories:create` | make a factory, which its maker then manages |

- **The scope of a factory carries those of its agents**, such as `agents:runs:<slug>:read`, through `requires`. This service
  declares both and publishes them again when an agent joins or leaves, so access follows without a new grant. Checks ask for
  the scope of the agent, as they always did.
- **Triggers have scopes below `triggers:read`**: `triggers:agents:<slug>:read` for those that start the agent, and
  `triggers:factories:<id>:read` for those that start none. `trigger:agents:<slug>:fire` is below `trigger:fire`, and a trigger
  that chooses among agents needs it for each. Nobody has to give these by hand.
- **The scope names the id.** The vocabulary is one for every tenant, and two may have a factory with one name. General has the
  same id everywhere, so it has no scope: it takes `agents:types:read`.
- Whoever holds `agents:types:read` sees every factory, and `agents:types:write` and `triggers:write` cover every factory, as
  before. The right to write agents of one identity mode, such as `agents:types:delegated:write`, manages no factory: a factory
  and its limit are about agents of both.
- **What bounds a person stays.** Nobody gives an autonomous agent or a trigger a scope that they do not hold.
- **To move an agent** takes the right to write it in both factories, since the people of the new one get to it.
- **A trigger that starts agents of several factories** is seen with the right in one of them. To fire, switch or change it
  takes the right in all.
- **An import takes the place of an item of the console** only when the person who agrees may write that item where it is now:
  every one of its kind, or those of the factory it is in. A trigger takes the right for each agent it starts.
- An import is synced and disconnected by who may write what it holds. Its environments belong to no factory and take
  `agents:environments:write`.
- `/api/v1/policy/factories/{id}/people` of the policy service says who has access, and gives and takes the roles viewer,
  runner, builder and manager (`FactoryRoles` in `internal/platform/policy`). A role is an ordinary grant of the scopes of that
  factory alone. Who manages the factory may use it, and gives no more than they hold.

### Limits

`PUT /api/v1/factories/{id}/limit` sets what the agents of a factory may use and cost, beside what their maker holds. Who
manages the factory sets it, in the console on the tab **Limits** or with the MCP tool `factories.set_limit`.

```json
{"limit": {"connections": ["github"], "tools": null, "models": ["anthropic/*"], "skills": [],
           "internet": "hosts", "hosts": ["*.example.com"], "monthly_usd": 200}, "stop_agents": false}
```

| Field | Bounds |
|---|---|
| `connections` | connections, and the integrations that triggers listen on |
| `tools` | MCP servers, or one tool as `server:tool` |
| `models` | `family/name`, or `family/*` for a family |
| `skills` | the slugs of skill bundles |
| `internet`, `hosts` | `any`, `hosts` for those listed, or `none`. The hosts of an allowed connection are always reached. A scope `egress:<host>:connector` that a person typed is held to them |
| `monthly_usd` | what the runs may cost in a calendar month (UTC), with trials, evals and the grading of its agents |

- **A list that is `null` allows everything of its kind**, and an empty one nothing. `"limit": null` takes the limit away.
- **It holds for whoever saves**: an agent, a trigger, a changed environment, a move into the factory and a sync from the
  repository are refused when they go beyond it, also when who saves may not see the factory. `keelgate.yml` cannot set it.
- **A limit that agents are over already** answers 409 with their names. With `stop_agents` it is saved, and no run of those
  agents starts and none takes a message until they are changed. `GET` lists them as `stopped`. Triggers are not listed: one
  that is over the limit goes on until it is changed.
- **At the monthly limit** no run starts and none takes a message. A run at work ends its turn, and the cost that a start is
  held to is at most 10 seconds old. So the month can pass the limit by what is at work then and what starts in those seconds.
- **The cost of grading** is the one that was noted with each grade and eval. A grade that is made again keeps only its last
  cost, and a call that failed has none.
- **A run that waits in the queue** is held to the limit and the money again when its turn comes. It fails with the reason.
- **A delivery that a limit held back** has the outcome `over_limit`, and its event `triggers.delivery.over_limit.v1` the reason
  `factory_limit`. That of a ticket has `ticket_limit`.
- **Evals are held to them as well**, by the factory of the agent that they try. `grader_model` has to be one of `models`. A
  comparison that comes to the limit stops, and its `stop_reason` says so.
- It does not bound the scopes of the platform, such as that to start runs of another agent. The maker's own scopes do.
- General has no limit.

### Into a repository

A factory of the console can go into a repository. Who manages it does that on the tab **Repository**, or with the MCP tool
`factories.export`.

| Route | Does |
|---|---|
| `GET /api/v1/factories/{id}/export` | the files: `keelgate.yml`, and one for each agent, trigger and environment |
| `GET .../export/archive` | the same as a ZIP |
| `POST .../export` | opens a pull request with them |
| `DELETE .../export` | stops waiting for the pull request, which stays open |

- **The files are those that an import reads.** `folder` names where they go, `keelgate` when it is left out.
- **`left_out` names what a file cannot hold**, with the reason: a trigger that starts agents of several factories, runs a
  command or sends to a web address, and a name that a file does not allow. It stays in the console and goes on working. A
  connection is named, and its credential is never in a file. Memory, evals and runs are not exported. Whether a trigger is on
  is not in a file either: it stays as it is here, and is turned on and off here afterwards.
- **The pull request takes** the scopes `contents:write` and `pulls:write` of the connection for that repository, beside those of
  an import. The GitHub App needs the same permissions. The repository may have no `keelgate.yml`, and the folder no YAML file.
  A factory has one open pull request at a time. When GitHub refuses it, the answer is a 422 with `github_refused` and its reason.
- **Once it is merged**, which keelgate checks every minute, the factory follows the branch. It keeps its id, and so its people,
  limit and history. The import takes over the agents, triggers and environments of the pull request and nothing else, and what
  it brings is bounded by the scopes of the person who opened it. One that is closed and opened again is followed too, for four
  weeks after it was closed.
- **What changed here while the pull request was open stays as it is**, and so does what was moved to another factory, deleted or
  made again. Its item says so. **Replace** then takes what the repository says, and a sync that a person starts creates what was
  deleted. A run, or turning a trigger on or off, is no change.
- An environment that another repository or a file holds cannot follow this one, so its agents are left out of a pull request. A
  download has them.
- Every field of a resource has to come back from an export. `TestExport_SaysEveryFieldOf...` fails for one that does not.

### Changes to a factory from a repository

An agent or a trigger that a repository holds is changed there. `POST /api/v1/factories/{id}/proposals`, and **Propose change** in
the console, does that by a pull request:

```json
{"kind": "agents", "item_id": "...", "change": {"model_id": "anthropic/haiku"}, "title": "A smaller model"}
```

- `change` is what the `PATCH` of the agent or the trigger takes. **Nothing changes here** until the pull request is merged and
  synced. What it brings is bounded as any other change of the repository.
- **Only the lines of a field that changes are written anew.** Comments and the order of the file stay. A resource that is
  written in one line, or in another way that cannot be changed line by line, is written anew.
- **When the item moved on in the branch** since it was applied here, the answer is a 409 with `reason: file_moved` and the
  history of the file. A change that was refused here counts as one that moved on. With `on_top` the change is made on top of
  it, and what changed there stays: a list is merged item by item. For a value that changed on both sides, that of the proposal
  counts.
- A file that is written in a way that cannot be changed from here is a 422 with `file_not_changed`, and a pull request that
  GitHub refuses one with `github_refused`.
- It takes the right to write the item in its factory, and `contents:write` and `pulls:write` of the connection.
- A name, the switch of a trigger and the factory are not changed this way. A trigger is turned on and off here.
- `proposals` of the factory are the pull requests that are open. keelgate looks every two minutes, and forgets those that were
  merged or closed.

### From a repository: `keelgate.yml`

A repository can hold the environments, agents and triggers of a factory. `keelgate.yml` at its root says where they are. A
person imports it in the console under **Factories**, with **Import**, or with the MCP tool `agents.imports.create`.

```yaml
version: 1
name: Issue desk
description: Takes an issue to a pull request that is ready to merge.
resources: [keelgate]
```

| Field | Holds |
| --- | --- |
| `version` | `1` |
| `resources` | the folders and files with the resources, from the root of the repository |
| `name` | what the factory is called, at most 80 characters. Without it, the name of the repository |
| `description` | one sentence on what the agents do together, at most 200 characters |
| `flow` | how the work goes through them, for the diagram on the factory's page |

`description` and `flow` are for people. They start nothing and change no right.

**An older keelgate refuses a file with `description` or `flow`**, since it refuses every field it does not know. An import
that exists keeps its items and shows the error until the server is updated. Update keelgate first, then add the fields.

### The flow

keelgate knows which trigger starts which agent. It does not know the order of the steps, nor where a ticket goes back to.
`flow` says that:

```yaml
flow:
  lanes: [On the issue, On the pull request]
  starts:
    - title: Assigned
      note: issue, to the bot
      triggers: [issue-assigned]
      next: [spec]
  steps:
    - id: spec
      title: Spec
      kind: work
      lane: On the issue
      agents: [writer]
      next: [build]
    - id: build
      title: Build
      kind: work
      lane: On the pull request
      agents: [builder]
      triggers: [stage-build]
      next: [check]
    - id: check
      title: Check
      kind: check
      lane: On the pull request
      description: Runs the change and looks for harm.
      agents: [tester, guard]
      triggers: [stage-check]
      next:
        - step: merge
          note: accepted
      returnsTo:
        step: build
        note: fails, twice at most
    - id: merge
      title: Merge
      kind: person
      lane: On the pull request
```

`lanes` are the rows of the diagram from the top, at most 6. Leave them out to have one row. Each of `starts`, at most 12,
is an event from outside. A step that nothing leads to shows its own triggers as its start:

| Field of a start | Holds |
| --- | --- |
| `title`, `note` | what happens, and a few words more |
| `triggers` | the triggers that it fires |
| `next` | the steps it leads to |

`steps` are in the order of the work, 1 to 30:

| Field of a step | Holds |
| --- | --- |
| `id` | its name in the flow: small letters, digits and single hyphens |
| `title` | its name for people |
| `kind` | `work`, `check`, `decide`, `watch`, or `person` for what a person does outside keelgate |
| `lane` | one of `lanes`. Needed when there are any |
| `description` | what happens here, at most 300 characters |
| `agents` | the agents that work here. A `person` has none, and every other kind has one at least |
| `triggers` | the triggers that start them when the step before is done |
| `next` | the steps that follow |
| `returnsTo` | the step that the work goes back to |

In `next` and `returnsTo` a step is its `id`, or `step` with a `note` of at most 30 characters. A title and a lane have at
most 40. `next` may not lead back to a step before it: that is what `returnsTo` is for. A trigger stands in one place, and
has to start an agent of the step it leads to. A flow that breaks a rule is refused with the file, as a wrong resource is.

Without `flow` the console draws one step for each agent, from the triggers and from the runs that an agent's work started.

### What the agents of a factory did

`GET /api/v1/factories/{id}/activity` says where the tickets are and how each step did. It counts the runs of the
factory's agents that the caller may read, as the run list does, and `others_hidden` says that there are others.

- **The step of a run** is the step that its trigger starts with this agent. For any other trigger, and for a run that a
  person started, it is the only step the agent works at. When there are several, `step` is empty: it is not known.
- **`steps`** has the figures of the last 7 days: `runs`, `median_ms` of the runs that ended, `cost_usd`, and `sent_back`, how
  often a ticket's next run stood at a step before this one. It is `null` for a step that none comes before. A read takes
  the newest 2000 runs, and `capped` says that there are more.
- **`tickets`** are the link chains, and the single runs with an issue or a pull request, that have a run in the last 30 days
  or an open one, at most 50. `step` and `run` say where a ticket is, and `path` lists its runs with their steps.
- **`handovers`** counts the runs of one agent that the work of another one started. Only a factory without a `flow` has them.

keelgate does not know whether a check passed, nor whether a pull request was merged. A ticket whose last run ended is
`resting`, whatever became of it.

## The instance registry

Every container is a row in `runtime_instances`, written before the container starts. The enforcement proxy reads it:

```
GET /internal/runtime/instances?tenant=<id>&addr=<ip>
-> 200 {"id","tenant_id","kind","agent_type_id","run_id","addr","state","generation"}
-> 404 when no live instance of the tenant holds the address
```

Only the SYSTEM principals `proxy` and `egress-gateway` may call it. A bind, a removal and a loss publish a message on the
Redis pub/sub channel `keelgate:runtime:instances`, after the row is written, with the JSON payload
`{"op":"bound|removed|lost","id","tenant_id","addr","generation"}`. A cache invalidates on it and refetches on a miss; a
message that fails to publish is logged and healed by the cache's maximum age.

An agent instance and its sandboxes are the principal `token.AgentPrincipalID(tenant, slug)` (`agent:<tenant>/<slug>`),
which is also what the agent's policy grants and its delegations name.

## Files the bundle mounts

| Setting | File | Content |
| --- | --- | --- |
| `agents.connectionRegistryPath` | `connections.json` | the tenants' connections |
| `agents.integrationRegistryPath` | `integrations.json` | the integrations |
| beside `agents.connectionRegistryPath` | `mcp-servers/servers.json`, `oauth-clients/oauth-clients.json` | the MCP servers and OAuth clients |
| `agents.tenantsPath` | `tenants.yaml` | the tenants registry |
