# Sandboxes

In keelgate, a sandbox is an isolated container that an agent provisions for its run when its task needs compute or tooling, such as building and testing code. `keelgate-agents` creates the sandbox on the agent's tenant network when the agent calls `provision_sandbox`, and removes it when the run ends. See [sandboxes](../concepts/sandboxes.md) for environments, sandbox images and the tools an agent uses to manage its sandbox.

![Sandbox](../diagrams/sandbox.svg)

The sandbox and the agent container run on the same host and share the run's volumes. `keelgate-shell` runs every shell command the agent issues inside the sandbox, while the agent harness stays in the agent container.

## Sandbox container

Each sandbox is a single container named `sandbox-<run>` that runs `sandbox-exec` from the environment's image. It has its own address on the tenant network, which the registry records, so the proxy attributes its requests to the agent type and the run. Its egress passes the same attribution, policy and credential checks as the agent container's.

A sandbox runs the agent's own code. It runs as a non-root user with the default seccomp profile, `no-new-privileges`, all capabilities dropped and a read-only root file system. The environment's size sets its CPU and memory limits. Its home directory, `/tmp`, build caches and installed tools live on a volume of its own, which the engine does not cap by size. The container holds no engine socket and no credential.

## Services and tools

A service of the environment's software is a container named `kg-svc-<run>-<name>` that joins the sandbox's network namespace. It has no address of its own: it answers on `localhost`, and what it sends carries the sandbox's address, so the proxy checks it as the run. It gets the sandbox's hardening, neither the proxy variables nor the organization's CA, and writes only to anonymous volumes and tmpfs, which go with it. The driver waits for its ports from a throwaway container in the same namespace, which also reads the kernel's socket tables: a service that listens anywhere outside the loopback, on any port, TCP or UDP, is refused and removed. The driver then dials the ports on the sandbox's own address and refuses the service when one answers there. Both are done again at each later provision.

A service has no registry row. The driver finds it by the label `keelgate.sandbox-run`, removes it before its sandbox, and sweeps a service whose sandbox is gone. A service that does not start is named in the agent's answer and does not fail the sandbox. The next provision tries it again, and starts one that stopped.

A tool is the volume `kg-software-<name>-<version>-<digest>`, filled once from the tool's image by a container without a network and marked with `.complete`. Every run mounts it read-only, and `sandbox-exec` puts its `exports` folder before `PATH`. A tool volume that no sandbox mounted for 14 days is removed. The 14 days count from the last start of `keelgate-agents` at the earliest.

## Running commands

Commands reach the sandbox over gRPC:

1. `keelgate-agents` mints a token for the run when it provisions the sandbox.
2. The session-manager writes the sandbox's address and the token into the run's workspace. Landlock keeps every other run on the container out of that workspace.
3. `keelgate-shell` checks for the address on every command and streams the command to `sandbox-exec` on port 50051 with the run's token. Without a sandbox it refuses the command and tells the agent to call `provision_sandbox`.
4. `sandbox-exec` rejects any call without the token. Another run on the same agent that finds the address cannot execute commands in the sandbox.

`sandbox-exec` also has `Attach`, an exec with standard input, behind the same token. Accepted [plugin hooks and local MCP servers](../guides/use-plugins.md#accept-hooks-and-local-servers) run through it: Claude Code starts `keelgate-shell plugin-hook` for each event, and every harness starts `keelgate-runtime-mcp plugin-server` in place of the server. Neither runs a plugin's program in the agent container, and neither starts a sandbox.

After each command, `sandbox-exec` adds a line for each new skill, command, agent, rule and instruction file of a repository to the command's output, in the folders of Claude Code, Codex, Cursor, Copilot and OpenCode, unless the agent does not use what repositories bring. After an output over 16 KiB, it adds them at the start of the next command's output.

## Volumes

The driver creates two kinds of named volume for runs, besides the shared tool volumes:

| Volume | Holds | Removed with |
| --- | --- | --- |
| `kg-ws-<key>` | The workspace of the agent container: a directory for each run placed on it, at `/workspaces/<run>` | The agent container |
| `kg-sbx-<run>` | The sandbox's home directory, `/tmp`, build caches and installed tools | The sandbox |

A pool container exists before its runs, and an engine cannot add a volume to a running container, so a run cannot have a workspace volume of its own. The agent container mounts one workspace volume for all its runs instead, as it always did. The sandbox mounts that volume by subpath, scoped to its run, so it sees its own run's directories and no sibling run's. The sandbox directory, `/workspaces/<run>/sandbox`, is a directory of the run's workspace, so the harness and the shell see the same files with no mount between them. The mount plan decides which paths a sandbox shares, so the path layout is the same for the harness and the shell. The engine needs each subpath to exist, so a short-lived helper container creates them before the sandbox starts. Named volumes work the same on all three engines. Docker Desktop keeps them inside its VM and rootless Podman under the user's home, and a host path would differ on each. Because both containers run on one host, nothing shares the volumes over the network. Landlock confinement inside `keelgate-session-runner` is unchanged.

## Capacity

A sandbox counts against the host memory budget, `agents.scheduling.hostMemoryBudget`, with the agent containers. The memory of its services counts with it, in one decision before the sandbox is created. A sandbox that cannot be placed inside the budget stays pending until capacity frees. When the provisioning budget runs out, the run records `sandbox_lost` with the reason.

## When a sandbox dies

If a sandbox dies mid-run, the agent's next command fails to reach it and `keelgate-shell` asks the session-manager for a new one. The session-manager provisions a new sandbox through `keelgate-agents` within these limits:

| Limit | Setting | Default |
| --- | --- | --- |
| Attempts | `agents.guardrails.sandboxProvisionAttempts` | 3 |
| Wait before a retry, doubling each time | `agents.guardrails.sandboxProvisionBackoffSecs` | 5 seconds |
| Total time across attempts, at most 600 | `agents.guardrails.sandboxProvisionBudgetSecs` | 600 seconds |

Everything in the lost sandbox is gone, including installed tools and build caches. The new sandbox starts fresh.

A sandbox that runs out of memory is replaced at the same size. The agent is told which files were lost and to call `replace_environment` with a larger environment.

When every attempt fails, the run records `sandbox_lost` with the reason: the engine's message for a container that could not be created or started, or the container's state for one that never became ready. The `sandbox_status` failed event carries the same detail. The agent cannot provision another sandbox until a person replies to the run.

## Related decisions

- [Docker runtime](../adr/2026-12-15-docker-runtime.md)
- [Sandbox provisioning and shell proxy](../adr/2026-05-11-sandbox-provisioning-and-shell-proxy.md)
- [Sandbox exec trust boundary](../adr/2026-09-18-sandbox-exec-trust-boundary.md)
- [Agent workspace model](../adr/2026-05-11-agent-workspace-model.md)
- [Sandbox environments](../adr/2026-10-03-sandbox-environments.md)
- [Environment software and sizes](../adr/2026-12-23-environment-software-and-sizes.md)
- [Agent run guardrails](../adr/2026-09-29-agent-run-guardrails.md)
