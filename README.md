<picture>
  <source media="(prefers-color-scheme: dark)" srcset=".github/assets/banner-dark.svg">
  <img src=".github/assets/banner-light.svg" alt="keelgate: Run your own agent factory. Stay in control." width="100%">
</picture>

**Run a factory of AI agents on your real systems, without giving them your keys.**

An agent factory is a team of agents that passes work along. One writes the spec, one builds, others check, and a person merges. keelgate is the open source platform you host to run it, with Claude Code, Codex and Evo Harness.

It starts each agent when there is work, runs it in its own sandbox on a host you own, and decides what every request may do. A failed check sends the work back, and an agent that gets stuck asks you.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset=".github/assets/factories-dark.png">
  <img src=".github/assets/factories-light.png" alt="A factory in the console. Triggers from GitHub and a schedule start the work. On the issue: spec, spec check and spec review. On the pull request: build, build check, QA and review. A failed check goes back, twice at most, and a person has the last word. Badges show where each ticket is." width="100%">
</picture>

Make a factory in the console, or keep it in a repository, where its agents, triggers and flow are files that you review like code. Import yours, or start from [keelgate-factory](https://github.com/evoelsewhere/keelgate-factory).

Each factory has its own people, from viewer to manager, and a limit on what its agents may use and cost in a month. Move one from the console into a repository with a pull request, and propose later changes from the same forms.

Triggers for these platforms are built in.

<p>
  <picture>
    <source media="(max-width: 600px) and (prefers-color-scheme: dark)" srcset=".github/assets/platforms-phone-dark.svg">
    <source media="(max-width: 600px)" srcset=".github/assets/platforms-phone-light.svg">
    <source media="(prefers-color-scheme: dark)" srcset=".github/assets/platforms-dark.svg">
    <img src=".github/assets/platforms-light.svg" alt="GitHub, GitLab, Slack, Atlassian Jira, Plane and Alertmanager." width="100%">
  </picture>
</p>

For these tools, the console has a template: the trigger, its prompt and the steps to follow in the tool.

<p>
  <picture>
    <source media="(max-width: 600px) and (prefers-color-scheme: dark)" srcset=".github/assets/templates-phone-dark.svg">
    <source media="(max-width: 600px)" srcset=".github/assets/templates-phone-light.svg">
    <source media="(prefers-color-scheme: dark)" srcset=".github/assets/templates-dark.svg">
    <img src=".github/assets/templates-light.svg" alt="Datadog, Dynatrace, Elastic, Grafana, PagerDuty, Sentry, ServiceNow and Zabbix." width="100%">
  </picture>
</p>

An alert that repeats goes to the run it started, and so does the news that it is over. In ServiceNow, an agent can also write its findings into the record. The templates for Grafana and Zabbix were tried with the real tools. The others follow the documentation of their tool and wait for a trial on a real account.

Any other system can start an agent through a webhook.

## Everything in your harness

<p>
  <picture>
    <source media="(max-width: 600px) and (prefers-color-scheme: dark)" srcset=".github/assets/harnesses-phone-dark.svg">
    <source media="(max-width: 600px)" srcset=".github/assets/harnesses-phone-light.svg">
    <source media="(prefers-color-scheme: dark)" srcset=".github/assets/harnesses-dark.svg">
    <img src=".github/assets/harnesses-light.svg" alt="Claude Code, Codex and Evo Harness, each with plugins, skills, commands, subagents, rules and MCP servers." width="100%">
  </picture>
</p>

keelgate runs the harness itself, so an agent works the way you know it. Install a plugin once and its skills, commands, subagents, rules and MCP servers work in all three. Its hooks run in Claude Code and Evo Harness, after you accept them.

## How it works

<picture>
  <source media="(prefers-color-scheme: dark)" srcset=".github/assets/how-it-works-dark.svg">
  <img src=".github/assets/how-it-works-light.svg" alt="People, and your systems through triggers, start work in the control plane. It starts an agent and its sandbox in the organization&#39;s network. The egress gateway is the only way out: it knows who is calling and what is allowed, and adds the credential before a request reaches models, MCP tools or other services." width="100%">
</picture>

The gateway answers three questions about every request:

- **Who is calling?** Each agent has its own identity. It works with its own access, or for the person who started it and never beyond what that person may do.
- **What is it allowed to do?** You decide by host, by model and by single tool. Everything else is refused.
- **How does it connect?** The gateway adds the credential on the way out, so a prompt that tricks the agent finds no key to steal.

You watch each run as it works, answer when it asks, or stop it. What it did and what it cost stay on record.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset=".github/assets/runs-dark.png">
  <img src=".github/assets/runs-light.png" alt="The Runs page: runs in progress as cards, and finished runs by day with their time, tool calls and cost." width="100%">
</picture>

[ARCHITECTURE.md](ARCHITECTURE.md) describes the parts.

## What works with it

| | |
|---|---|
| **Agents** | Claude Code, Codex, Evo Harness |
| **Work comes from** | GitHub, GitLab, Slack, Plane, Atlassian, Alertmanager, any webhook, a schedule, the API or a person |
| **Models** | Anthropic, OpenAI, Amazon Bedrock, Google Vertex AI, Azure, and any OpenAI-compatible provider |
| **Tools** | Any MCP server, with each tool allowed on its own |
| **Knowledge** | Skills and plugins from GitHub or an upload |
| **Sandboxes** | Languages, command line tools, browsers and services such as a database |

Budgets cap a run, an agent, a person or the whole organization. Graders score finished runs against questions you write. The event log keeps who did what, and why it happened.

## Try it

You need Docker with Compose, `make`, `openssl` and a Unix shell: Linux, macOS, or Windows with WSL2.

1. Point the local names at your machine, in `/etc/hosts` and, on Windows, also in `C:\Windows\System32\drivers\etc\hosts`:

   ```text
   127.0.0.1 local.keelgate.evoelsewhere.asia
   127.0.0.1 api.local.keelgate.evoelsewhere.asia
   127.0.0.1 dex.local.keelgate.evoelsewhere.asia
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

One host with Docker Engine or rootless Podman is enough. Bring a host name for the console and one for the API, a TLS certificate for both, and an OpenID Connect provider for sign-in. The [Compose bundle](deploy/compose/README.md) takes it from there.

## keelgate builds keelgate

A factory of agents that run on keelgate develops this repository. A label on a GitHub issue starts the first one, and each verdict sets the label that starts the next. Agents write the spec, build it, check it and use it. A person merges.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset=".github/assets/factory-dark.svg">
  <img src=".github/assets/factory-light.svg" alt="The factory. On the issue: spec, spec check and spec review. On the pull request: build, build check, QA and review. A failed check returns the ticket, twice at most. A person merges, and answers when an agent asks. A watcher restarts stuck tickets, a coordinator carries out comments, and a project board shows the stage." width="100%">
</picture>

[keelgate-factory](https://github.com/evoelsewhere/keelgate-factory) holds the agents, and describes the stages, the rules and how to turn it on.

## Contribute

The services are in Go under [`backend/`](backend), the console is in Next.js under [`frontend/`](frontend/README.md). Start with the [contributing guide](CONTRIBUTING.md).

Report bugs and ask for features in [GitHub issues](https://github.com/evoelsewhere/keelgate/issues), and vulnerabilities privately, as the [security policy](SECURITY.md) describes.

[Apache License 2.0](LICENSE)

The icons of the console's sidebar are from [Solar Icons](https://www.figma.com/community/file/1166831539721848736) by 480 Design, [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/), with changes.
