# Environment Software and Sizes - Product Requirements Document

**Status:** Approved  
**Created:** 2026-12-23  
**Last Updated:** 2026-12-23  
**Owner:** khuonghung  
**Stakeholders:** People who set up environments, agent owners, whoever runs the server

---

## Executive Summary

An environment today is an image and a size. With this change a person also ticks the software a project needs, such as PostgreSQL, Redis, Java or a browser for Playwright, and every sandbox of that environment starts with it. Sizes come from what Docker on the server really has, so a person can only choose a size that can run, and sees how much is left.

---

## Problem Statement

### Current State

A sandbox runs one of four built-in images (base, Go, Python, Node) or an image the team built and registered. The sizes are Small, Medium, Large and Custom, under a platform maximum of 2 CPU, 4 GB and 10 GB disk.

### User Pain Points

*   **No database:** An agent cannot run the integration tests of a service that needs PostgreSQL or Redis. A sandbox runs without root and cannot start containers, so `docker compose up` and Testcontainers do not work in it.
*   **No browser:** An agent that changes a web page cannot open it, take a screenshot or run the Playwright tests.
*   **One language per image:** A project with a Go backend and a Node frontend needs an image that somebody builds, pushes and maintains.
*   **Sizes that mean nothing:** Large equals Medium on a new install, because the default and the maximum are the same. A server with 12 CPUs and 64 GB offers the same 2 CPUs and 4 GB as a small one.
*   **Sizes that cannot run:** An administrator can raise the maximum above what the server has. The environment saves, and each run then fails with a message about host memory.

---

## Goals and Objectives

### Primary Goals

1.  A person sets up an environment for a common software project in the console, without building an image.
2.  An agent can build, start and test a project that has a database, a queue and a web page inside its sandbox.
3.  Every size a person can choose fits the server, with the software counted in.

### Success Metrics

*   An agent runs the integration tests of a project with PostgreSQL and Redis, and its Playwright tests, in an environment made only by ticking boxes.
*   No environment can be saved that the server could never start.

### Non-Goals

*   Docker inside a sandbox. It needs rights a sandbox must not have. The services below replace what a project starts with Compose.
*   Production data or databases that outlive a run.
*   Android emulators and iOS builds, which need hardware access or macOS.
*   GPUs.

---

## User Stories

### US-001: Choose software

**As a** person who sets up environments,  
**I want to** tick the software a project needs,  
**So that** agents start with it instead of trying to install it.

**Acceptance Criteria:**

- [ ] The environment form has a **Software** step with a search and the groups of the [catalogue](#catalogue).
- [ ] A template fills the step in: **Web app** (Node, Chromium, PostgreSQL, Redis), **Go service**, **Python service**, **Java service**, **Data work**.
- [ ] Each entry says what it is, its version and how much memory and disk it adds. One entry has one or more versions, such as PostgreSQL 16, 17 and 18.
- [ ] Software works with every sandbox image, the team's own ones included.
- [ ] Two entries that cannot run together, such as two databases on one port, are refused with the reason.
- [ ] The size step shows the total of the sandbox and its software.

### US-002: Use the software

**As an** agent in a run,  
**I want to** know what is there and how to reach it,  
**So that** I use it at once.

**Acceptance Criteria:**

- [ ] The agent's instructions name the software of its environments from the start, and say that Docker does not exist and what to use in its place.
- [ ] `list_environments` names the software of each environment, so that the agent chooses the right one.
- [ ] When the sandbox is ready the agent is told each address, variable and command, with a short hint on how to use it, and where to read that again.
- [ ] The person who sets up the environment sees what the agent is told.
- [ ] A service answers on `localhost` at its usual port before the first command runs. Its address is also in the usual variable, such as `DATABASE_URL` or `REDIS_URL`.
- [ ] The command-line client of a service comes with it, such as `psql` with PostgreSQL.
- [ ] Playwright finds the browser without a download.
- [ ] When a service stops or runs out of memory, the agent gets a message that names it, and can restart it.
- [ ] A service starts empty in each run and is deleted with the sandbox.

### US-003: Sizes that fit the server

**As a** person who sets up environments,  
**I want to** see what the server can give,  
**So that** the size I choose works.

**Acceptance Criteria:**

- [ ] The size step says what Docker has, what keelgate may use of it and what is free now, such as "This server: 12 CPU, 9.7 GB. For agents: 7.7 GB, 3 GB free now".
- [ ] The presets are Small (1 CPU, 2 GB), Medium (2 CPU, 4 GB), Large (4 CPU, 8 GB) and X-Large (8 CPU, 16 GB). One that does not fit the server cannot be chosen and says why.
- [ ] The step says how many sandboxes of this size fit at the same time.
- [ ] A size above the server's CPUs, or above the memory for agents less the 1 GB of the agent itself, is refused by the API too.
- [ ] The disk size is a limit only where Docker can enforce it, and the step says so when it cannot.
- [ ] After the server shrinks, an environment that no longer fits is marked in the list, and a run that uses it says so instead of "no room".

### US-004: Limits of the platform

**As an** administrator,  
**I want to** keep control of sizes and software,  
**So that** one environment cannot take the whole server.

**Acceptance Criteria:**

- [ ] The largest size is **Automatic** (what the server can run) on a new install, and an administrator can set a lower one in **Platform settings**.
- [ ] `KEELGATE_HOST_MEMORY_BUDGET` can be left out. It is then the memory Docker reports, less 2 GB for keelgate. Today it is 6 GB on every server.
- [ ] An administrator can turn catalogue entries off.

### US-005: Software of the team's own

**As an** administrator,  
**I want to** add a service from an image,  
**So that** agents can use a system the catalogue does not have.

**Acceptance Criteria:**

- [ ] The form asks for the image, the port, the variables, the memory and how to tell that it is ready.
- [ ] The image is checked and pinned to its digest, as a sandbox image is.

### US-006: Setup script and variables

**As a** person who sets up environments,  
**I want to** run a script once and set plain variables,  
**So that** every run starts with the checkout and its dependencies in place.

**Acceptance Criteria:**

- [ ] The script runs before the agent's first command, with the environment's software and access.
- [ ] Its home folder is kept, and the next run of the same agent starts from it.
- [ ] A person sees when it last ran, its output when it failed, and can clear what is kept.
- [ ] A script that fails does not stop the run.
- [ ] Variables are for settings that are not secret, and the form says so.

### US-007: Suggestions from a repository

**As a** person who sets up environments,  
**I want to** point at a repository,  
**So that** the software and the size are filled in for me.

**Acceptance Criteria:**

- [ ] A person picks a repository of a connected GitHub integration, or drops files such as `compose.yaml` and `package.json`.
- [ ] Each suggestion says which file it comes from, and can be left out.
- [ ] Something in `compose.yaml` that the catalogue does not have is named.

### US-008: Sizes from use

**As a** person who sets up environments,  
**I want to** see how much memory runs used,  
**So that** I do not hold memory nobody needs.

**Acceptance Criteria:**

- [ ] After 5 runs an environment shows the highest memory of its runs in 30 days, and suggests a smaller or larger size when one fits better.
- [ ] A run that ran out of memory is counted and named.

---

## Catalogue

Part 1 ships what most projects need. Every version and digest is pinned in the repository and updated with a release.

| Group | Part 1 | Part 2 |
|---|---|---|
| Databases | PostgreSQL (with pgvector), MySQL, Redis | MariaDB, MongoDB, SQL Server, ClickHouse |
| Search and vectors | | OpenSearch, Qdrant |
| Queues | | RabbitMQ, Kafka, NATS |
| Stand-ins for outside systems | Mailpit (catches e-mail) | S3-compatible storage, WireMock (made-up HTTP APIs), an OpenID Connect provider for sign-in tests |
| Browser | Chromium for Playwright | Firefox and WebKit |
| Languages | Node, Java with Maven and Gradle | Rust, .NET, PHP with Composer, Ruby, C and C++ tools (clang, CMake, Ninja), other versions of Go and Python |
| Quality and security | | Semgrep, Trivy, Gitleaks, ShellCheck, k6 |
| Infrastructure | | OpenTofu, and the command lines of AWS, Azure and Google Cloud |
| Documents and media | | Pandoc, LibreOffice, FFmpeg, ImageMagick, Graphviz |

Before an entry ships, its licence is checked for use this way. MongoDB, SQL Server and Terraform have terms of their own, which is why the infrastructure row names OpenTofu.

---

## Proposed Solution

There are two kinds of software, and the form shows them in one list.

*   **A tool** is a program the agent runs, such as Java or Chromium. It is a folder the sandbox gets read-only, so it works with every sandbox image and is stored once on the server.
*   **A service** is a server the project talks to, such as PostgreSQL. It runs in a container of its own beside the sandbox, with its own memory limit, and shares the sandbox's network. The agent reaches it on `localhost`.

### What was tried

By hand, on Docker 29 under WSL2, with the limits a sandbox has (no root, no capabilities, read-only root file system):

*   PostgreSQL 18 and Redis 8 ran beside the sandbox image and answered on `localhost`. PostgreSQL was ready in about 5 seconds and used 39 MB when idle, and Redis 6 MB.
*   Another container on the same organization's network could reach the PostgreSQL port, because PostgreSQL listened on every address. Services must listen on `127.0.0.1` only.
*   Chromium for Playwright 1.66 ran in the base sandbox image from a read-only folder that holds the browser, its libraries and fonts (419 MB with Playwright). It opened a page, ran its script and took a screenshot. The image itself was not changed. Chromium's own process sandbox was off, since it needs rights a sandbox does not have.

---

## Scope

### In Scope

1.  **Part 1:** sizes from the server, services and tools, the part 1 catalogue, templates, and the same fields in the `Environment` file.
2.  **Part 2:** the part 2 catalogue, and services of the team's own (US-005).
3.  **Part 3:** a setup script, plain variables, suggestions from a repository and sizes from use (US-006 to US-008).

### Out of Scope

*   Building images in keelgate.

---

## Requirements

### Security

- [ ] A service gets the limits a sandbox has: no root, no capabilities, a read-only root file system and no new privileges.
- [ ] A service listens on `127.0.0.1` only, so that no other run or agent can reach it.
- [ ] A service has no way out of its own. What it sends is attributed to the run and checked like the sandbox's own traffic.
- [ ] A service gets no credential of the organization. Its password is made up for the run.
- [ ] Every image is pinned to a digest.
- [ ] A tool cannot be changed from a sandbox, since other runs share it.

### Reliability

- [ ] The memory of services counts towards the memory budget, together with the sandbox's, in one decision. A sandbox never starts without its services.
- [ ] A sandbox and its services are removed together, also after a crash or a restart of keelgate.
- [ ] The first use downloads an image. The form says how large it is, and an administrator can download it ahead.

---

## Risks and Mitigations

| Risk | Impact | Mitigation |
|---|---|---|
| Services make a small server full sooner | Runs wait | The form shows how many fit, services have small limits by default, and idle agents give their memory back |
| Pinned versions go stale | Known defects in a database image | `make software-update` refreshes every pin, and the change is reviewed and ships with a release |
| Playwright of a project and the browser differ in version | Playwright asks for a download that is blocked | The entry has more than one version, and the message names the one to choose |
| A project expects another port or password | Tests fail | The usual ports and variables, and part 2's own services |

---

## Alternatives Considered

### More built-in images

One image for each combination. Four languages, three databases and a browser already make dozens, and a team that needs one more tool is back to building its own.

### Install at the start of a run

The agent installs what it needs with a package manager. That takes minutes in every run, needs root for most packages and opens the network to more hosts.

### Databases inside the sandbox

The database runs as a process of the sandbox. It needs no new container, but it has to be in the image, shares the sandbox's memory, and a build that uses too much memory takes the database down with it.

---

## Open Questions

None that stop the ADR. The licence of each part 2 entry is checked before it is added.

---

## Appendix

### Related Documents

*   [Sandbox Environments](sandbox-environments.md)
*   [Bundled Sandbox Images](bundled-sandbox-images.md)
*   [Docker Runtime](docker-runtime.md)
*   [Console Administration](console-administration.md)
