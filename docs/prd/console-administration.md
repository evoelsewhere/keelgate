# Console Administration - Product Requirements Document

**Status:** Approved  
**Created:** 2026-12-23  
**Last Updated:** 2026-12-23  
**Owner:** khuonghung  
**Stakeholders:** Operators who install keelgate, platform admins, tenant admins

---

## Executive Summary

After an install has started and its organization is declared, everything else an admin sets up will be possible in the browser. The operator starts the platform and applies one `KeelgateTenant` file with the organization and its sign-in, as today. From then on nobody edits a file there or runs `keelgate apply`, unless the organization changes or their team chooses to keep its configuration in files. This continues [Console Setup](console-setup.md), which covers model providers, GitHub and the coding CLIs.

---

## Problem Statement

### Current State

[Console Setup](console-setup.md) moves two kinds of configuration into the console. These still exist only as files that someone edits on the server and applies with `keelgate apply`:

| What | Resource | Needed for |
| --- | --- | --- |
| Slack, GitLab, Plane, Atlassian | `Integration` | Events, tools and access for agents in those systems |
| Connections | `Connection` | An agent calling an API with a credential it never sees |
| MCP servers | `MCPServer` | Tools for agents |
| OAuth clients | `OAuthClient` | Applications that sign people in with keelgate |
| Skill marketplaces | `SkillMarketplace` | Skills from a team's repository |
| Sandbox images | `SandboxImage` | An environment with the team's own tools |
| Graders | `Grader` | Scoring the runs of an agent |

The console lists most of them and can change none. Agents, environments, triggers, roles, budgets, virtual models and skill bundles can already be created in the console.

Some settings are files of the Compose bundle: the product name and theme, how long events are kept by default, and the default and largest size of an environment. A change to one needs a restart.

### User Pain Points

*   **Server access for daily work:** A new MCP server or a rotated token needs SSH.
*   **One directory for everything:** `keelgate apply` deletes what the directory does not hold. A person who applies part of it removes the rest.

---

## Goals and Objectives

### Primary Goals

1.  An install with an organization is set up in the browser, from the model provider to the first agent run.
2.  Every kind in the table above can be created, tested, changed and deleted in the console.
3.  Settings of the platform that need no restart by nature can be changed in the console without one.
4.  Files stay a full alternative, with the rules of Console Setup: each item has one owner, and neither way changes the other's items.

### Factory Value

*   **Agent effectiveness:** Tools, skills and access reach an agent on the day a team asks for them.
*   **Repeatability:** One set of forms and checks replaces YAML written by hand.
*   **Factory management:** Every change has a person, a time and an event.

### Success Metrics

*   An operator runs the install commands, declares the organization, opens the console, and completes a first agent run without another file.
*   Every kind that `keelgate apply` accepts can also be created in the console, except `KeelgateTenant` and what [What stays on the server](#what-stays-on-the-server) lists: some providers and MCP servers.

### Non-Goals

*   Organizations and sign-in in the console. They stay in `KeelgateTenant` files. A design for them was written and withdrawn on 2026-12-23 ([ADR](../adr/2026-12-23-console-first-setup-and-organizations.md)).
*   Replacing files. A team that reviews its configuration in Git keeps doing so.
*   Moving an item from files to the console or back. An export of console items as files can come later.
*   Settings the platform needs before it can serve a page. See [What stays on the server](#what-stays-on-the-server).

---

## User Stories

### US-001: See what is left to set up

**As a** platform admin,  
**I want to** see the open steps of a new install when I sign in,  
**So that** I reach a first agent run without reading a guide.

**Acceptance Criteria:**

- [ ] The home page lists a model provider, GitHub and a first agent until each exists, to the people who may add it.
- [ ] Each step leads to the page where it is done, and the list can be dismissed.

### US-003: Connect Slack, GitLab, Plane and Atlassian

**As a** tenant admin,  
**I want to** connect each of them with a form that says where every value comes from,  
**So that** they work like the GitHub integration.

**Acceptance Criteria:**

- [ ] Each form lists the steps in the other system, with the webhook and callback addresses to copy.
- [ ] Slack is created from a prepared app manifest, so that its scopes and events are right.
- [ ] Each credential is tested before it is saved. The page then shows whether the first event has arrived.
- [ ] Credentials can be replaced and are never shown.

### US-004: Add connections, MCP servers and OAuth clients

**As a** tenant admin,  
**I want to** add each of them in the console,  
**So that** agents and applications get access when they need it.

**Acceptance Criteria:**

- [ ] A connection has a host, a kind of credential and the credential.
- [ ] An MCP server has an address and, when needed, credential headers. "Test connection" lists its tools before it is saved.
- [ ] An OAuth client has a name and its redirect addresses, which must be https or loopback.
- [ ] Deleting an item that an agent uses is refused, and the agents are named.

### US-005: Add skill marketplaces, sandbox images and graders

**As a** tenant admin,  
**I want to** register each of them in the console,  
**So that** a team can bring its own skills, tools and checks.

**Acceptance Criteria:**

- [ ] Skills are imported from a marketplace or a repository, or uploaded, as [Skill Import and Upload](skill-import-and-upload.md) describes.
- [ ] A sandbox image is checked when it is added, and the page shows the download and why an image is not usable.
- [ ] A Grader is written and changed on the agent's Grades tab. A change creates a new version, as it does today.

### US-006: Change platform settings

**As a** platform admin,  
**I want to** change the product name, the theme, how long events are kept and the sizes of environments,  
**So that** they need no file and no restart.

**Acceptance Criteria:**

- [ ] A settings page shows each value, its default and who changed it last.
- [ ] A value that the operator has set in a file is shown and cannot be changed.
- [ ] A theme is checked before it is used, and the default can always be restored.

---

## Scope

### In Scope

The parts ship as separate pull requests. The numbers continue those of Console Setup, whose part 2 is GitHub and part 3 the CLI setup. Organizations were to be a part of part 4 and were withdrawn.

| Part | Content | Why in this order |
| --- | --- | --- |
| 4 | The open steps of a new install (US-001) | It leads to what Console Setup added. |
| 5 | Connections, MCP servers and OAuth clients (US-004) | What teams change most often. |
| 6 | Slack, GitLab, Plane and Atlassian (US-003) | They use the storage of the GitHub part. |
| 7 | Skill marketplaces, sandbox images and Graders (US-005) | A working platform does not need them. |
| 8 | Platform settings (US-006) | Rarely changed. |

Part 2 changes in one way: it stores console items in a form that every kind can use, not in a table for integrations alone. The service that writes them for the other services is the same for all kinds.

### What stays on the server

These stay on the server. Most are needed before the platform can serve a page, or are given to the container engine, and are set once:

*   the organizations and their sign-in, in `KeelgateTenant` files,
*   in `.env`: the host names, the ports and the TLS certificate,
*   the database and Redis passwords, the session secret, the signing key and the two encryption keys,
*   the component credentials and their digests,
*   the container engine's socket, the memory agents may use together, and the versions of the images,
*   where telemetry is sent,
*   a private certificate authority, through `compose.override.yaml`.

In a `KeelgateTenant` file, besides sign-in:

*   its `admins` ([Organization Admins](../adr/2026-12-23-organization-admins.md)),
*   its own event retention, `managesPlatform` and `apiAuthoring`.

Options that an operator sets for what the console does not offer:

*   `KEELGATE_ENDPOINTS_ALLOW_PRIVATE`, so that the console accepts an address on the operator's own network,
*   Bedrock, Vertex AI and Azure model providers, as `InferenceProvider` files,
*   MCP servers for every organization, and those that forward the caller's identity, as `MCPServer` files,
*   the addresses of a GitHub Enterprise Server, in the configuration of `keelgate-agents` and the skills service,
*   the limits of the install, such as the concurrent runs, the idle timeouts and the pool of idle containers.

Upgrades and backups also stay commands on the server.

### Out of Scope

*   Sign-in with a password that keelgate stores. An identity provider stays required.

---

## Requirements

### Security

*   The rules of Console Setup hold for every kind: credentials are encrypted at rest, are never returned, and are only sent to the address they were saved with.
*   An address entered in the console is reached only when it is public, unless the operator allows private ones.
*   Each kind has its own write scope, which only `platform-admin` holds by default. Platform settings hold for every organization, so only the admins of one of them can change them.
*   A tenant that is locked to files refuses changes in the console, as it does today.

### Reliability

*   A change is in effect within 15 seconds, with no restart.
*   `keelgate apply` never changes or removes a console item, also with an empty directory. An install that declares its organization and nothing else is complete.

---

## Risks and Mitigations

| Risk | Mitigation |
| --- | --- |
| Two ways to configure confuse a team. | Every item says where it is managed, and a tenant can be locked to files. |

---

## Open Questions

1.  Do large installs want an export of console items as files, so that they can move to Git later? It is not planned here.
