<picture>
  <source media="(prefers-color-scheme: dark)" srcset=".github/assets/banner-dark.svg">
  <img src=".github/assets/banner-light.svg" alt="keelgate: Put agents to work. Stay in control." width="100%">
</picture>

keelgate is an open source control plane that runs AI agents on a host you own. You bring the agent, such as Claude Code, Codex or OpenCode. keelgate gives it a sandbox, an identity, permissions, credentials it never sees, and a budget, and records what it does.

It is not an agent framework, a model router or an LLM wrapper.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset=".github/assets/dashboard-dark.png">
  <img src=".github/assets/dashboard-light.png" alt="The Dashboard: runs waiting and running, spend, what needs attention and what each agent spent." width="100%">
</picture>

## Why

An agent on a laptop acts with its developer's own access and leaves no record. That does not hold once agents work unattended, for a team, on real systems. keelgate answers three questions about every agent:

| Question | Answer |
|---|---|
| **Who is it?** | Each agent has its own identity. It acts with its own access, or for the person who started the run and never beyond what that person may do. |
| **What can it access?** | Each request is checked against policy before it goes out. What is not allowed is refused and recorded. |
| **How does it connect?** | A proxy is the only way out of the agent's network. It adds the credential to the request, so the agent never holds one. |

## What you get

- **Runs.** Each run works in its own sandbox container. Watch it live, reply when it waits for you, or stop it.
- **Triggers.** Start a run from a webhook, a schedule, a platform event, the API or the console. A routed trigger lets a model choose which agent takes the work.
- **Integrations.** GitHub, GitLab, Slack, Plane and Atlassian, as sources of work and as systems agents act on.
- **Tools.** Connect MCP servers and choose, tool by tool, what each agent may call.
- **Models.** One gateway for Anthropic, OpenAI, Amazon Bedrock, Google Vertex AI, Azure and any OpenAI-compatible provider, with routing, usage and spend.
- **Budgets.** Limits per run, agent, person, role or organization. A request over a limit is refused.
- **Environments.** Choose the languages, tools and services a sandbox starts with.
- **Skills and plugins.** Import them from GitHub or upload them, and give them to agents in bundles.
- **Graders.** Score finished runs against questions you write.
- **Audit.** Runs, trigger deliveries, sign-ins and every change to agents and policy are events you can search and follow live.
- **Dashboard.** See what needs you, what is running and what it costs, in an arrangement of your own.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset=".github/assets/runs-dark.png">
  <img src=".github/assets/runs-light.png" alt="The Runs page: runs in progress as cards, and finished runs by day with their time, tool calls and cost." width="100%">
</picture>

Set all of this up in the console, or keep agents, triggers, models and roles in files and apply them.

## Try it on your machine

You need Docker with Compose, `make`, `openssl` and a Unix shell: Linux, macOS, or Windows with WSL2.

1. Point the local names at your machine, in `/etc/hosts` and, on Windows, also in `C:\Windows\System32\drivers\etc\hosts`:

   ```text
   127.0.0.1 local.keelgate.evoelsewhere.asia api.local.keelgate.evoelsewhere.asia dex.local.keelgate.evoelsewhere.asia
   ```

2. Build and start everything. The first run builds the images, so it takes a while.

   ```bash
   git clone https://github.com/evoelsewhere/keelgate.git
   cd keelgate
   make up
   ```

3. Open <https://local.keelgate.evoelsewhere.asia> and sign in as `dev@local.keelgate.evoelsewhere.asia` with the password `password`. This account exists only in the local setup.

4. The Dashboard lists what is left to set up, such as a model provider or GitHub. Add a provider first, because agents need a model to run.

`make down` stops keelgate and keeps your data. `make reset` deletes the data and starts again. `make help` lists the rest.

## Run it on a server

keelgate runs on one host with Docker Engine or rootless Podman. You need a host name for the console and one for the API, a TLS certificate that covers both, and an OpenID Connect provider for sign-in.

The [Compose bundle](deploy/compose/README.md) explains the services and the settings, and [`deploy/compose/.env.example`](deploy/compose/.env.example) lists every value to fill in. Organizations and their sign-in are declared in a file, like [this example](deploy/local/tenants/example.yaml).

## How it works

<picture>
  <source media="(prefers-color-scheme: dark)" srcset=".github/assets/how-it-works-dark.svg">
  <img src=".github/assets/how-it-works-light.svg" alt="People, and your systems through triggers, start work in the control plane. It starts an agent and its sandbox in the organization&#39;s network. The egress gateway is the only way out: it knows who is calling and what is allowed, and adds the credential before a request reaches models, MCP tools or other services." width="100%">
</picture>

[ARCHITECTURE.md](ARCHITECTURE.md) describes the parts.

## Find your way in the code

| Folder | What it holds |
|---|---|
| [`backend/`](backend) | The Go services, one binary for each folder in `backend/cmd` |
| [`frontend/`](frontend/README.md) | The console, in Next.js, and its design system, Hades |
| [`deploy/`](deploy/compose/README.md) | The Compose bundle, and the resources of the local setup |
| [`software/`](software) | The languages and tools an environment can include, each version pinned |

To change the code, start with the [contributing guide](CONTRIBUTING.md). `make check` runs the checks for what you changed, and [AGENTS.md](AGENTS.md) holds the conventions for people and coding agents alike.

## Help and security

Report bugs and ask for features in [GitHub issues](https://github.com/evoelsewhere/keelgate/issues). Report a vulnerability privately, as the [security policy](SECURITY.md) describes.

## License

[Apache License 2.0](LICENSE)
