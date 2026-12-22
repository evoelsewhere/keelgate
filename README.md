<picture>
  <source media="(prefers-color-scheme: dark)" srcset=".github/assets/banner-dark.svg">
  <img src=".github/assets/banner-light.svg" alt="keelgate: Put agents to work. Stay in control." width="100%">
</picture>

[![Release](https://img.shields.io/github/v/release/evoelsewhere/keelgate?include_prereleases&sort=semver&label=release&labelColor=17191C&color=0072F5)](https://github.com/evoelsewhere/keelgate/releases) [![CI](https://img.shields.io/github/actions/workflow/status/evoelsewhere/keelgate/ci.yml?branch=main&label=CI&labelColor=17191C)](https://github.com/evoelsewhere/keelgate/actions/workflows/ci.yml) [![CodeQL](https://img.shields.io/github/actions/workflow/status/evoelsewhere/keelgate/codeql.yml?branch=main&label=CodeQL&labelColor=17191C)](https://github.com/evoelsewhere/keelgate/actions/workflows/codeql.yml) [![OpenSSF Scorecard](https://img.shields.io/ossf-scorecard/github.com/evoelsewhere/keelgate?label=openssf%20scorecard&labelColor=17191C)](https://scorecard.dev/viewer/?uri=github.com/evoelsewhere/keelgate) [![Artifact Hub](https://img.shields.io/endpoint?url=https://artifacthub.io/badge/repository/keelgate&labelColor=17191C)](https://artifacthub.io/packages/search?repo=keelgate) [![License](https://img.shields.io/badge/license-Apache%202.0-0072F5?labelColor=17191C)](LICENSE) [![Discord](https://img.shields.io/discord/1544486672476016723?label=discord&labelColor=17191C&color=0072F5)](https://keelgate.evoelsewhere.asia/discord)

Run a software factory on a single host you own.

keelgate is an open source control plane for running agent factories in production. An agent on a laptop runs with its developer's credentials and leaves no audit trail of what it did. keelgate makes those agents safe to run at scale.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset=".github/assets/factory-dark.svg">
  <img src=".github/assets/factory-light.svg" alt="The keelgate delivery factory: a ticket moves through spec, spec review by a person, build, QA and review by a person, and leaves as a merged pull request. keelgate gives every agent identity, policy, credentials, triggers, sandboxes and budgets." width="100%">
</picture>

keelgate is not an agent framework, a model router, or an LLM wrapper. It runs the agent harnesses you already use, such as Claude Code, Codex and OpenCode, on Docker, and governs everything they do.

- **Agent execution.** Every agent works in a durable run inside its own sandbox, started by a webhook, queue, schedule, the API or a person.
- **Identity.** Every agent has its own identity. Autonomous agents act with their own access, and delegated agents act for the person who started the run and can never do more than that person can.
- **Policy.** Every action by a person or an agent is evaluated against policy before it runs.
- **Connectivity.** Agents never handle credentials. keelgate intercepts outbound calls and injects a scoped, just-in-time credential.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset=".github/assets/console-dark.png">
  <img src=".github/assets/console-light.png" alt="The keelgate console Agents page: agent count, active and completed runs, token use, spend by agent, and the runs in progress." width="100%">
</picture>

## Getting started

- **Try keelgate locally:** Run `make setup`, then `make up`. The [local development guide](docs/contributing/local-development.md) has the details.
- **Run keelgate on a host:** Install it with the [deployment guide](docs/guides/deployment.md).
- **Work on keelgate:** Read the [contributing guide](CONTRIBUTING.md).

## Agent factories

In keelgate, an agent factory is a group of agents that are connected, each with a different role, and work towards a goal. A factory can be wired through various triggers, and include human gates to observe and interact with the factory at any step.

- **Autofix:** Hunts for bugs, verifies issues and fixes them as pull requests.
- **SRE:** Triages alerts, proposes fixes as pull requests and sweeps your cloud costs.
- **Feature:** Turns a feature request into an approved spec, splits it into tasks and builds each task as a pull request.

## Documentation

- [Website](https://keelgate.evoelsewhere.asia): What keelgate is and who it's for.
- [Concepts](docs/concepts/runs-and-sessions.md): Runs, sandboxes, identity, connectivity, events and Graders.
- [Architecture](ARCHITECTURE.md): How keelgate works.
- [Docs](https://docs.keelgate.evoelsewhere.asia): Comprehensive platform documentation.
- [Contributing](CONTRIBUTING.md): Start here if you want to contribute.

## Community

Ask questions, get help and show what you've built on [Discord](https://keelgate.evoelsewhere.asia/discord). Report bugs and request features in [GitHub issues](https://github.com/evoelsewhere/keelgate/issues).

## Security

Report vulnerabilities by following the [security policy](SECURITY.md). Do not open a public issue for a suspected vulnerability.

## License

Licensed under the Apache License, Version 2.0. See [LICENSE](LICENSE).
