# Agent execution

In keelgate, agents run as governed containers on one host. Each agent process runs inside a shared runtime orchestrated by the `session-manager`, which owns the lifecycle of a run: it runs the agent process under Landlock, provisions an isolated workspace, provisions the tools the agent has access to and starts the agent. Every agent you create holds its own identity, known as an agent type. Each agent type runs on session-manager containers that `keelgate-agents` binds to it from a tenant pool.

Agents hold no credentials in their session or environment. An agent's access outside its container is governed by the control plane: the [enforcement proxy](egress-gateway.md) adds the token on every request and evaluates policy before the request goes further.

![Agent container lifecycle](../diagrams/agent-runtime.svg)

See [creating an agent](../guides/create-an-agent.md) for configuring an agent type's identity, behaviour and access.

## Runtime interface

`keelgate-agents` starts and stops containers through narrow interfaces that one provisioner implements on the Docker driver, and never touches the engine directly. They name what the scheduler needs: create a pool, bind an instance to an agent type, mark it busy, shrink and grow its memory reservation, remove it, and create and remove a sandbox. The Docker driver speaks the Docker Engine API, which Podman serves too, so one driver covers Docker Engine, Docker Desktop and rootless Podman. The scheduler, the scaler and the run scheduler do not know which engine runs underneath. See [Docker runtime](../adr/2026-12-15-docker-runtime.md).

A container the driver creates is hardened: a non-root user, the default seccomp profile, `no-new-privileges`, no capabilities except the few the session runner needs, a read-only root file system where the harness allows it, and a user namespace where the engine provides one. Landlock confines the harness inside it.

## Components

| Component | Runs in | Job |
| --- | --- | --- |
| `keelgate-agents` | Control network | Owns agent types, starts and removes containers, starts runs and provisions sandboxes |
| `session-manager` | Agent container | Hosts every run on the container |
| `keelgate-session-runner` | Agent container | Wraps the agent harness and confines it to its workspace and its own binaries with Landlock |
| `keelgate-runtime-mcp` | Agent container | Gives the harness the tools to provision sandboxes and manage its environment |
| `keelgate-shell` | Agent container | Sends the harness's shell commands into the run's sandbox |

## Pool and binding

Each tenant keeps a pool of unbound session-manager containers. `agents.pool.size` (default 2) sets how many the tenant keeps ready. Runs multiplex onto an agent type, so a run does not need its own container, and scaling agent runs is independent of the [sandboxes](sandboxes.md) they use.

When an agent needs a container, `keelgate-agents` binds a ready pool container to it. The bind updates the container's row in the runtime registry and the pool refills with a new container. The bind is complete when the container's `GET /health/bound` check passes, which needs the proxy to hold the agent's platform token. A run starts its session after the check passes. Only `keelgate-agents` can write the registry. See [identity](identity.md).

Runs that use only MCP servers need no sandbox and finish inside the agent container.

## Scaling

The scaler in `keelgate-agents` binds and removes each agent's containers from the agent's pending, starting and active runs and the memory each container reports:

- **Placement:** A run takes the oldest ready container whose memory use is below `agents.scheduling.placementWatermark` (default 0.70) of its limit.
- **Pressure:** The session-manager kills its newest run when memory use passes `agents.scheduling.pressureLimit` (default 0.90) of the limit.
- **Limits:** An agent runs at most `agents.scheduling.maxReplicas` containers (default 10) and at most its own `maxConcurrentRuns`.
- **Host budget:** Placement refuses a container that would take the sum of hard memory limits past `agents.scheduling.hostMemoryBudget`.
- **Start budget:** A pending run fails after `agents.scheduling.startBudgetSecs` (default 180) when no container is ready or coming up for it.

A container that stops unexpectedly is never restarted. The scaler removes it, and `keelgate-agents` ends its runs within about 20 seconds: an active run fails with `subprocess_exit`, and an idle run completes. A message sent before that ends the run at once and gets a 409, and the next run starts on another container.

## Warm and cold agents

Two timers count from the end of an agent's last run and release its capacity:

- **Warm:** After `agents.scheduling.warmAfterSecs` (default 300), the driver lowers the agent containers' memory reservation to the warm size in place. The hard limit is unchanged, so the shrink never kills the process. A warm agent keeps at least `agents.scheduling.minReplicas` containers, and a container grows back to its full reservation before its next run starts.
- **Cold:** After `agents.scheduling.coldAfterSecs` (default 1800), the driver stops and removes the agent's containers and deletes their volumes. The agent's next run binds a pool container and records an `agent_waking` event.

## Rollouts

A change to an agent's framework or model rolls its containers. The scaler binds new containers first and removes each old one once a new one passes the bound check. An old container drains its runs for up to `agents.scheduling.drainGracePeriodSecs` (default 3600), and scale-down waits until the roll ends. The engine never evicts a container on its own, so there is no disruption budget to set.

## Agent harnesses

The session-manager drives every agent harness through the Agent Client Protocol (ACP). One runner owns the harness process and turns its ACP session into keelgate's run events. A profile for each harness holds its command, configuration files and session settings.

| Profile | Harness | ACP adapter |
| --- | --- | --- |
| `claude-code` | Claude Code | `claude-agent-acp` |
| `codex` | Codex | `codex-acp` |
| `opencode` | OpenCode | `opencode acp` |

Every profile sends model calls through the inference gateway and gives the harness only the MCP servers the agent holds grants on. The runner allows every permission prompt from the harness, and the sandbox, Landlock and policy enforce access. The Claude Code profile removes the built-in tools `WebSearch`, `WebFetch`, `PushNotification`, `DesignSync` and `AskUserQuestion`.

## Per-run sandbox

When an agent's task requires compute or tooling, it can provision a [sandbox](sandboxes.md) for its run. The sandbox is ephemeral. It is removed when the run ends or the agent stops using it.

## Outbound path

No credential is brokered into or stored in an agent's environment, session or sandbox. Every outbound request leaves the container on its tenant network, where the only reachable address is the enforcement proxy:

1. The agent makes a bare request with no credential.
2. The proxy attributes the request by source address.
3. The proxy evaluates the request against policy and denies it or continues.
4. For a platform service, the proxy adds the agent's platform token. For an external system, the agent must have provisioned a sandbox, and the proxy mints and injects a just-in-time credential for the destination.

See [connectivity](connectivity.md) for a detailed walkthrough of the outbound path.

## Run grading

[Graders](../concepts/graders.md) score every run of an agent when it ends. `keelgate-agents` queues one grade job per Grader of the run's agent in the transaction that ends the run. Every `keelgate-agents` replica runs a grading worker that claims due jobs. A job survives a replica restart.

```mermaid
sequenceDiagram
    autonumber
    participant AG as keelgate-agents (run end)
    participant W as grading worker (keelgate-agents)
    participant ID as identity
    participant IG as inference-gateway
    participant DB as Postgres
    participant UI as console
    AG->>DB: run ends, queue a grade job per Grader
    W->>DB: claim due jobs
    W->>ID: mint service token for grader:#lt;tenant#gt;
    ID-->>W: short-lived token
    W->>W: build the run snapshot and fit it to the decision model's window
    W->>IG: System One call with the Grader's questions
    IG-->>W: answers with probabilities
    W->>DB: score against thresholds, store the grade and verdict
    UI->>DB: read the run's grades
```

The worker calls the decision model as the tenant's grading principal, a service principal `grader:<tenant>` whose grant covers the models the tenant's Graders use. The tenant's budget ceiling bounds its spend. A failed call retries with backoff, and the last failed attempt records the grade as `error`. See [identity](identity.md) for how `keelgate-agents` obtains the token.

## Related decisions

- [Docker runtime](../adr/2026-12-15-docker-runtime.md)
- [Run and session lifecycle](../adr/2026-05-11-run-and-session-lifecycle.md)
- [Agent execution infrastructure](../adr/2026-05-11-agent-execution-infrastructure.md)
- [Per-session home isolation](../adr/2026-06-04-per-session-home-isolation.md)
- [Sandbox provisioning and shell proxy](../adr/2026-05-11-sandbox-provisioning-and-shell-proxy.md)
- [Demand-driven agent scaling](../adr/2026-11-09-demand-driven-agent-scaling.md)
- [Agent cold tier](../adr/2026-11-22-agent-cold-tier.md)
- [ACP as the single agent harness protocol](../adr/2026-11-07-acp-agent-harness-protocol.md)
- [JIT credential brokering in the egress gateway](../adr/2026-06-06-jit-credential-brokering-egress-gateway.md)
