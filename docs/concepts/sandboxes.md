# Sandboxes

A sandbox is an isolated container that an agent provisions for its run when a task needs compute or tooling beyond its runtime, such as building and testing code. Each sandbox is created from an environment definition. An environment definition is a composition of:
- A sandbox image
- Configured system resources
- Optional software, such as a database or a language toolchain
- Optional connectivity and egress

> [!NOTE]
> Runs that only use MCP servers do not need a sandbox and can complete their task inside the agent's container. Shell commands run only in a sandbox.

See [agent execution](../architecture/agent-execution.md) for how the runtime and the sandbox fit together.

## Lifecycle

The agent decides when it needs a sandbox. The runtime MCP server gives it three tools:

| Tool | What it does |
| --- | --- |
| `list_environments` | Lists the environments the agent can use |
| `provision_sandbox` | Starts a sandbox in one of them |
| `replace_environment` | Switches to another environment when the task changes |

Each run has at most one sandbox at a time. The sandbox is ephemeral and is deleted when the run ends or is terminated.

## Environments

Environments are the composable definition that the platform uses to expose sandboxes to agents. When [creating an agent](../guides/create-an-agent.md), you can attach one or more environments to the `agent-type`, this allows the agent to choose the appropriate environment for its task. An agent with no attached environment provisions a sandbox on `keelgate-base` at the default size.

## Sandbox images

Every tenant has these sandbox images:

| Image | Includes |
| --- | --- |
| `keelgate-base` | Common CLI tools, Go, Python and uv |
| `keelgate-go` | `keelgate-base` plus golangci-lint, buf and protoc |
| `keelgate-node` | `keelgate-base` plus Node LTS and pnpm |
| `keelgate-python` | `keelgate-base` plus ruff and pytest |

Platform teams can [register their own](../guides/create-an-environment.md#register-a-sandbox-image) for a tenant with a `SandboxImage` file. Custom sandbox images are useful when teams want to pre-install dependencies, toolchains and bundle together a `devcontainer` like experience for their agents to use in runs. This can significantly reduce the build and test time of coding agents operating on a repository, and can be useful for packaging your own tools for an agent to use in its sandbox. A custom image must be built on `keelgate-sandbox-base`. keelgate checks this when the file is applied, and pins the image to its digest.

The container engine downloads an image the first time a sandbox uses it. The next sandboxes start without the download.

## Software

A sandbox has no root, so an agent cannot install or start a database in it, and Docker does not exist there. An environment names the software instead, from keelgate's catalogue:

| Kind | Examples | How a sandbox gets it |
| --- | --- | --- |
| Tool | `psql`, language toolchains | A folder mounted read-only under `/opt/keelgate/software`, with its commands on the `PATH` |
| Service | PostgreSQL, Redis, Kafka, a test sign-in provider | A container beside the sandbox that answers on `localhost` |

The agent is told what there is in its instructions, in `list_environments`, in the answer of `provision_sandbox` and in `$WORKSPACE/.keelgate/software.md`. A service starts empty in each sandbox. When one stops, `provision_sandbox` starts it again and says why it stopped.

## Egress

A sandbox does not hold any credentials. All of its egress is forced through the `egress-gateway`, which evaluates the request against the agent's identity and policy, then injects a just-in-time credential for the destination. See [connectivity](../architecture/connectivity.md) for the outbound path.

## Related decisions

- [Sandbox environments](../adr/2026-10-03-sandbox-environments.md)
- [Bundled sandbox images](../adr/2026-10-07-bundled-sandbox-images.md)
- [Environment software and sizes](../adr/2026-12-23-environment-software-and-sizes.md)
