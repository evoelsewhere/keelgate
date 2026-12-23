# Environment Software and Sizes

**Status:** Accepted
**Date:** 2026-12-23
**Deciders:** khuonghung
**Technical Story:** [Environment Software and Sizes PRD](../prd/environment-software-and-sizes.md). Extends [sandbox-environments](2026-10-03-sandbox-environments.md) and [docker-runtime](2026-12-15-docker-runtime.md).

---

## Context

An environment is a sandbox image, a size and what it may reach. A project also needs a database, a browser or a second language, and today that takes an image of the team's own. A sandbox has no root, no capabilities and a read-only root file system, so an agent cannot install or start these itself. Sizes are fixed numbers that ignore the server.

This decision touches two of the platform's questions. *What can it access?* Software must not open a way around the proxy or to another run. *How does it connect?* A service in a sandbox gets no credential of the organization.

---

## Decisions

### D1. Two kinds of software

*   **A tool (chosen for programs the agent runs)** is a folder mounted read-only at `/opt/keelgate/software/<name>`. It works with every sandbox image, because they all share the base's system libraries.
*   **A service (chosen for servers)** is a container beside the sandbox.
*   **One image for each combination (rejected):** the number of images grows with every entry.
*   **Installing at the start (rejected):** it takes minutes in every run, needs root and opens more hosts.
*   **Docker in the sandbox (rejected):** it needs rights that end the isolation.

### D2. A service joins the sandbox's network namespace

The service container starts with the network mode `container:<sandbox>`. It has no address of its own, answers on `localhost`, and what it sends carries the sandbox's address, so the proxy attributes and checks it as the run.

A port that listens on every address is reachable from other containers of the organization. Each catalogue entry therefore binds `127.0.0.1`, and the driver proves it: once the port answers on `localhost`, it dials the same port on the sandbox's own address and refuses the service when that answers too. This also covers services a team adds.

A service has the sandbox's hardening: a user other than root, no capabilities, no new privileges, a read-only root file system, a memory and a process limit. It writes only to anonymous volumes and tmpfs, which go with the container. It gets neither the proxy variables nor the organization's CA.

### D3. One memory decision

The sandbox's container carries the memory of the sandbox and all its services in its `keelgate.memory` label, and a service's container carries none. The budget is checked once, before the sandbox is created, so a sandbox never starts and then finds no room for its database.

Service containers are found by the label `keelgate.sandbox-run=<run>`. They have no registry row. They are removed with the sandbox, and the reconcile at start removes those whose sandbox is gone.

### D4. Where tools are stored

The platform builds one image for each tool version, `<prefix>software-<name>-<version>:<tag>`, released with keelgate. The payload lies in `/software`. On first use the driver fills the named volume `kg-software-<name>-<version>-<digest>` from the image with a throwaway container that copies and then writes `/.complete`. A volume without the mark is filled again. The volume is mounted read-only, and every run shares it. A volume no environment uses for 14 days is removed.

Docker's image mounts would avoid the copy, but they need Docker 28 and Podman differs.

Tools come from conda-forge, whose packages can live at any fixed path and exist for both architectures. Each tool has a lock file with the hash of every package. Chromium, Firefox and WebKit come from Playwright with their libraries beside them. Only the commands an entry names are put on the `PATH`, through `/opt/keelgate/software/<name>/exports`, so a tool never shadows a command of the image by accident.

### D5. The catalogue is data

`backend/internal/platform/software` embeds `services.yaml` and `tools.yaml`. A service names an upstream image by tag and digest. keelgate does not redistribute it: the engine pulls it from its publisher. An entry whose publisher asks for acceptance of terms, such as SQL Server, is off until an administrator turns it on.

```yaml
- name: postgresql            # a DNS label, the key in an environment
  label: PostgreSQL
  group: databases            # databases, search, queues, stand-ins, browsers, languages, quality, infrastructure, documents
  description: SQL database, with pgvector.
  homepage: https://www.postgresql.org
  terms: ""                   # an address when an administrator has to accept terms
  default: "18"
  versions:
    - {version: "18", tag: "pgvector/pgvector:pg18-trixie", digest: "sha256:..."}
  uses: [postgresql-client]   # tools that come with it
  # a service
  port: 5432
  user: "999:999"
  command: ["postgres", "-c", "listen_addresses=127.0.0.1"]
  env: {POSTGRES_USER: dev, POSTGRES_DB: dev, POSTGRES_PASSWORD: "{{password}}"}
  volumes: [/var/lib/postgresql]
  tmpfs: [/var/run/postgresql, /tmp]
  memory: 512Mi               # the default limit, which an environment can raise
  start_seconds: 60
  variables: {DATABASE_URL: "postgresql://dev:{{password}}@localhost:5432/dev"}
  usage: "Connect with $DATABASE_URL or run psql, which is signed in. The database is empty: run the project's migrations first."
---
- name: java                  # a tool
  versions:
    - {version: "21", download_mb: 220}
  commands: [java, javac, mvn, gradle]
  variables: {JAVA_HOME: "/opt/keelgate/software/java/env/lib/jvm"}
  usage: "java, mvn and gradle are on the PATH."
```

`{{password}}` is made up for each sandbox. Templates live in `templates.yaml`: a label, an image, software and a preset size.

### D6. What an environment stores

New columns of `environments`: `software` (a list of name, version and optional memory), `variables` (a list of name and value) and `setup_script`. An environment without them behaves as before. The `Environment` file has the same fields: `software`, `variables`, `setupScript`.

Saving refuses an unknown or turned-off entry, two entries on one port, one entry twice, a variable the platform or an entry sets, and a total above the largest size. An environment that names a version a later release dropped keeps working on the default version and is marked.

A variable is not a secret. The form says so, and a value that looks like a known kind of key is refused.

### D7. Sizes from the engine

The engine's `Info` gives the CPUs and the memory. On Docker Desktop that is the virtual machine, which is what counts.

*   **Memory for agents.** `KEELGATE_HOST_MEMORY_BUDGET` is `auto` when it is not set: the engine's memory less 2 GiB, and never less than half of it.
*   **Largest size.** It is automatic unless an administrator sets one: all CPUs, and the memory for agents less one agent container. A saved maximum above that is cut to it.
*   **Presets** are Small (1 CPU, 2 GiB, 5 GiB disk), Medium (2, 4, 10), Large (4, 8, 20) and X-Large (8, 16, 40). The default is Medium, or the largest preset that fits.
*   `GET /api/v1/environment-sizes` answers with the presets and why one does not fit, the engine's figures, what is free now and whether the engine can limit a disk.
*   The figures are read again every minute. An environment that no longer fits is marked, and a run says so.

### D8. Setup script

A script prepares the home folder, for example a checkout with its dependencies. It runs once and its result is reused.

`keelgate-agents` runs it through `sandbox-exec` after the sandbox and its services are ready and before the session learns the sandbox's token. No command of the agent can run before or during it. When it ends with 0, its home folder is copied into the volume `kg-setup-<key>`. The key is a hash of the agent, the environment, the script, the image digest, the software and the variables. The next sandbox with the same key starts from a copy.

The key holds the agent because the script reaches what that agent may reach. One agent's result never lands in another agent's sandbox.

A result is used for 7 days and removed after 14 days without use. A person can clear it. A script has 10 minutes. A script that fails does not stop the run: the agent gets a sandbox without the result and the end of the script's output.

### D9. Suggestions

*   **From a repository.** A person picks a repository of a connected GitHub integration, or drops the files. keelgate reads the names in the root folder and the content of `compose.yaml`, `package.json`, `go.mod`, `pyproject.toml`, `pom.xml`, `build.gradle`, `Cargo.toml`, `composer.json`, `Gemfile`, `global.json`, `playwright.config.*` and `.devcontainer/devcontainer.json`, and suggests image, software and size, each with its reason. Nothing is run and nothing is saved by it. The files are untrusted input with size limits.
*   **From use.** When a sandbox is removed, keelgate records its highest memory use from `memory.peak`, the CPU time, and whether something ran out of memory. After 5 runs in 30 days the environment shows what runs used and suggests a size.

### D10. Services of the team's own

They are stored as the console's sandbox images are: checked against the registry, pinned to a digest, with the registry's credentials encrypted. A person gives the image, port, user, command, variables, writable folders, memory and start time. They need `platform:sandbox-images:write`. An environment names one as `custom/<name>`.

### D11. How the agent knows

Software helps only when the agent uses it instead of trying to install it, or giving up when `docker compose` is missing. The agent is told at four moments, each time only what it needs then:

1.  **At the start of a run**, in the "Runtime environment" section of its instructions: one line for the default environment and one for each other, with the software's names and versions. It also says that Docker and `docker compose` do not exist here, and that the listed services take the place of a project's Compose file.
2.  **When it chooses**, in `list_environments`: the software of each environment.
3.  **When the sandbox is ready**, in the answer of `provision_sandbox` and `replace_environment`: for each service its address, variables and the entry's `usage`, for each tool its commands and `usage`, and the end of the setup script's output when it failed. A service that did not start is named with the reason.
4.  **Later**, in the file `$WORKSPACE/.keelgate/software.md`, which holds the same text. The answer names the file, so an agent that lost the text to a shortened context, or a helper it starts, reads it again.

Every catalogue entry has a `usage` of at most 300 characters. It names what an agent gets wrong without it, such as the Playwright version that matches the browser. It is a required field, also for a service a team adds, and the catalogue's tests refuse an entry without it.

When a service stops, `provision_sandbox` starts it again and says which one stopped and why. The instructions name that way back.

The person who sets up the environment sees this text in the form, under **What the agent is told**.

---

## Amendments

### 2026-12-23: who may read a repository (D9)

A suggestion needs `agents:environments:write`. A repository of github.com is read in one of two ways.

*   **Without a connection** it is read anonymously, so only a public repository can be read. A private one answers the same as one that does not exist.
*   **Through a GitHub connection** the person must hold two scopes of that connection for the repository: `metadata:read`, which the egress gateway checks while it lists the installation's repositories with the person's own token, and `contents:read`, which `keelgate-agents` checks against policy. The connection must be a GitHub App connection of the tenant whose owner is the repository's owner, on github.com. Any refusal answers 403 with one message, and no token is minted before all checks pass.

`keelgate-agents` then asks the egress gateway for a token of the connection narrowed to `contents: read`. **This adds `keelgate-agents` to the callers of the gateway's mint endpoint**, limited to GitHub App connections and to `contents: read` and `metadata: read`. A connection that belongs to no integration mints no token. The token covers the installation; `keelgate-agents` reads only the repository it checked, keeps the token for that request and returns it to nobody.

The repository is read as the archive of one commit, held in memory, within 100 MiB compressed, 512 MiB unpacked, 100,000 entries, 256 KiB a file, 40 files, 45 seconds and four reads at once. Besides the files D9 names, keelgate reads `pnpm-workspace.yaml`, `.nvmrc`, `.node-version`, `.python-version`, `.ruby-version`, `requirements.txt`, `rust-toolchain`, `rust-toolchain.toml` and the `package.json` of the workspaces of a monorepo, up to two folders deep. Links are not followed. Aliases of a YAML file are not expanded. A name repeated from a file is cut to 80 characters and loses its control and format characters.

### 2026-12-23: services of the team's own (D10)

*   The image needs a version tag or a digest. `latest` is refused.
*   The registry credentials are sealed for the tenant, the service and the registry host. A sandbox start gives them to the container engine with the pull, only for the image they are stored with. They are never logged, returned, put in a container label or told to the agent.
*   The declarative file has no new kind: a service of the team's own is made in the console or through the API only. An `Environment` file may name one as `custom/<name>`.

### 2026-12-23: setup scripts and use (D8, D9)

Made while building D8 and D9.

*   **The home folder of a sandbox with a script is `/home/keelgate`.** The sandbox's own path holds the run's id, and much of what a script installs, such as a Python environment, holds the path it was made at. The same folder stays mounted at the run's path too.
*   **The key also holds the access of the agent and the environment, and for a delegated agent the person who started the run.** Otherwise what one person's access fetched would land in another person's sandbox, and access taken away would live on in a copy.
*   **One run at a time runs the script of a key.** The others wait and start from its result, and go without it when it failed.
*   **A failed script's sandbox is replaced,** so that nothing it left behind, processes included, is there.
*   **Reading `memory.peak`.** The engine's API reports no peak on cgroup v2 and the socket proxy refuses exec. A throwaway container with the host's cgroup namespace, no network, no capability and a read-only root reads the files of every running sandbox and service. Starting a container takes a second or more, so no removal waits for one: it runs every 30 seconds, and a removal records what was read last. The kernel's figures are cumulative, so only the last half minute of a sandbox can be missed, and a sandbox that lived less has no figures.
*   **A larger size is suggested only after a run ran out of memory,** since the peak counts the file cache, which fills to the limit without harm.

### 2026-12-24: after a review (D2, D8, D11)

*   **Every socket of a service is checked, not only its ports (D2).** While the driver waits for a service, and at each later provision, a throwaway container in the sandbox's network namespace reads the kernel's socket tables. A socket of the service's user outside the loopback, on any port, over TCP, UDP or IPv6, refuses the service at once and names the port. A service that opens such a socket is reachable until it is removed, which takes under a second. When a service has the same user as the sandbox's commands, only its declared ports are checked once the agent works, since the agent may listen as it likes.
*   **The log of a service is bounded to 10 MiB, and each of its volumes to the environment's disk size** where the engine can limit one.
*   **A long preparation loses no sandbox (D8).** Downloads, services and a setup script can take longer than the session-manager's budget for a provision. It sends how long it waits, `keelgate-agents` answers before that with `sandbox_preparing`, and no attempt is counted. The agent is told to call again, and the next call waits for the same sandbox.
*   **The key also holds the scopes an agent was granted beside its connectors.** What a deleted agent's script kept is removed with the agent.
*   **The output of a failed script is shown only to those who may read the runs of the agent.** It is part of the run.
*   **The copy of a home folder is watched while it grows,** and is made only when the host has memory for the sandbox.
*   **An agent whose environments have no software is told nothing new,** the sentence about Docker included (D11).

---

## Consequences

*   A person sets up a project with a database and a browser without building an image.
*   A release builds one more image for each tool version and architecture. They change only when a lock file does.
*   The first sandbox with an entry waits for its download. An administrator can download it ahead.
*   Services make a sandbox larger. A small server runs fewer at once, and the form says how many.
*   Chromium runs without its own process sandbox, which needs rights a sandbox does not have. The sandbox's container is the boundary.
*   The commands of a tool are pinned by keelgate. A refresh is a script, `make software-update`, and a reviewed change.

---

## Related Decisions

- [Sandbox Environments](2026-10-03-sandbox-environments.md)
- [Bundled Sandbox Images](2026-10-07-bundled-sandbox-images.md)
- [Sandbox Workspace Mount](2026-10-08-sandbox-workspace-mount.md)
- [Docker Runtime](2026-12-15-docker-runtime.md)
- [Console Sandbox Images and Graders](2026-12-23-console-sandbox-images-and-graders.md)
