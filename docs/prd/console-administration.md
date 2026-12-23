# Console Administration - Product Requirements Document

**Status:** Approved  
**Created:** 2026-12-23  
**Last Updated:** 2026-12-23  
**Owner:** khuonghung  
**Stakeholders:** Operators who install keelgate, platform admins, tenant admins

---

## Executive Summary

After an install has started, everything an admin sets up will be possible in the browser. The operator starts the platform on the server once. From then on nobody edits a file there or runs `keelgate apply`, unless their team chooses to keep its configuration in files. This continues [Console Setup](console-setup.md), which covers model providers, GitHub and the coding CLIs.

---

## Problem Statement

### Current State

[Console Setup](console-setup.md) moves two kinds of configuration into the console. Eight more still exist only as files that someone edits on the server and applies with `keelgate apply`:

| What | Resource | Needed for |
| --- | --- | --- |
| Organization and sign-in | `KeelgateTenant` | Anyone signing in at all |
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

*   **No way in without a file:** A new install has no organization, so nobody can sign in. The first step after the start is a YAML file.
*   **The first admin depends on the identity provider:** A person is an admin only when their group there is called `platform-admin`. An install without that group has no admin.
*   **Server access for daily work:** A new MCP server or a rotated token needs SSH.
*   **One directory for everything:** `keelgate apply` deletes what the directory does not hold. A person who applies part of it removes the rest.

---

## Goals and Objectives

### Primary Goals

1.  A new install is set up in the browser, from the organization to the first agent run.
2.  Every kind in the table above can be created, tested, changed and deleted in the console.
3.  Settings of the platform that need no restart by nature can be changed in the console without one.
4.  Files stay a full alternative, with the rules of Console Setup: each item has one owner, and neither way changes the other's items.

### Factory Value

*   **Agent effectiveness:** Tools, skills and access reach an agent on the day a team asks for them.
*   **Repeatability:** One set of forms and checks replaces YAML written by hand.
*   **Factory management:** Every change has a person, a time and an event.

### Success Metrics

*   An operator runs the install commands, opens the console, and completes a first agent run without editing a declared file.
*   Every kind that `keelgate apply` accepts can also be created in the console.

### Non-Goals

*   Replacing files. A team that reviews its configuration in Git keeps doing so.
*   Moving an item from files to the console or back. An export of console items as files can come later.
*   Settings the platform needs before it can serve a page. See [What stays on the server](#what-stays-on-the-server).

---

## User Stories

### US-001: Set up a new install

**As an** operator,  
**I want to** open the console after the start and be led through the setup,  
**So that** my team can sign in without me writing a file.

**Acceptance Criteria:**

- [ ] An install without an organization shows a setup page instead of the sign-in page.
- [ ] The page asks for a setup code, which a command on the server prints. The code works once and expires after an hour. Without it the page changes nothing.
- [ ] The person enters the organization's name and the sign-in details of their identity provider. The page shows the redirect address to register there.
- [ ] "Test sign-in" signs the person in with those details before they are saved, and says what is wrong when it fails.
- [ ] The person who completes the test becomes the first admin, whatever their groups are.
- [ ] The next steps are a model provider, GitHub and a first agent. Each can be skipped and is found later in its own place.
- [ ] After the first admin exists, the setup page cannot be opened again.

### US-002: Manage organizations and sign-in

**As a** platform admin,  
**I want to** change sign-in and add an organization,  
**So that** a new client secret or a new team needs no server access.

**Acceptance Criteria:**

- [ ] An admin changes the display name, the email domains, the issuer, the client, the claim that selects members and how long events are kept.
- [ ] A change of the sign-in details is saved only after a test sign-in with them has worked.
- [ ] An admin chooses which groups of the identity provider are admins, and at least one person must remain one.
- [ ] An admin adds, suspends and removes an organization. Removing one names what is deleted with it and asks for its name.
- [ ] When sign-in is broken for everyone, a new setup code from the server opens the sign-in details, and nothing else.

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

The parts ship as separate pull requests. The numbers continue those of Console Setup, whose part 2 is GitHub and part 3 the CLI setup.

| Part | Content | Why in this order |
| --- | --- | --- |
| 4 | First setup, organizations and sign-in (US-001, US-002) | Until then every new install starts with a file. |
| 5 | Connections, MCP servers and OAuth clients (US-004) | What teams change most often. |
| 6 | Slack, GitLab, Plane and Atlassian (US-003) | They use the storage of the GitHub part. |
| 7 | Skill marketplaces, sandbox images and Graders (US-005) | A working platform does not need them. |
| 8 | Platform settings (US-006) | Rarely changed. |

Part 2 changes in one way: it stores console items in a form that every kind can use, not in a table for integrations alone. The service that writes them for the other services is the same for all kinds.

### What stays on the server

These are needed before the platform can serve a page, or are given to the container engine. They stay in `.env` and are set once:

*   the host names, the ports and the TLS certificate,
*   the database and Redis passwords, the session secret, the signing key and the two encryption keys,
*   the container engine's socket, the memory agents may use together, and the versions of the images,
*   where telemetry is sent.

Upgrades and backups also stay commands on the server.

### Out of Scope

*   Creating the application in the identity provider. The page shows the values to enter there.
*   Sign-in with a password that keelgate stores. An identity provider stays required.

---

## Requirements

### Security

*   The rules of Console Setup hold for every kind: credentials are encrypted at rest, are never returned, and are only sent to the address they were saved with.
*   An address entered in the console is reached only when it is public, unless the operator allows private ones.
*   The setup page gives nobody access without the setup code. The code is stored as a digest, wrong codes are limited, and every use is an event.
*   Each kind has its own write scope, which only `platform-admin` holds by default. Organizations and platform settings need a permission of the platform, not of one organization.
*   A tenant that is locked to files refuses changes in the console, as it does today.

### Reliability

*   A change is in effect within 15 seconds, with no restart.
*   `keelgate apply` never changes or removes a console item, also with an empty directory. An install that has never used files works without one.

---

## Risks and Mitigations

| Risk | Mitigation |
| --- | --- |
| Someone reaches the setup page of a new install before the operator. | The page needs a code that only the server prints. |
| A wrong sign-in change locks everyone out. | A test sign-in comes before saving, the last admin cannot be removed, and a setup code opens the sign-in details again. |
| An organization is removed by mistake. | It is suspended first, and removing it asks for its name and lists what goes. |
| Two ways to configure confuse a team. | Every item says where it is managed, and a tenant can be locked to files. |

---

## Open Questions

1.  Do large installs want an export of console items as files, so that they can move to Git later? It is not planned here.
