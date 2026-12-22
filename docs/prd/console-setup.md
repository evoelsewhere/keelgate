# Console Setup - Product Requirements Document

**Status:** In Review  
**Created:** 2026-12-23  
**Last Updated:** 2026-12-23  
**Owner:** khuonghung  
**Stakeholders:** Platform admins, tenant admins, people who use Claude Code, Codex or OpenCode through keelgate

---

## Executive Summary

A new admin will set up keelgate in the browser. They will add a model provider with its API key, connect GitHub, and run a first agent without opening a shell on the server. A person who uses a coding CLI will get one command that connects it. Declaring providers and integrations in files keeps working, and the console shows those items read-only.

---

## Problem Statement

### Current State

A model provider and an integration exist only after someone writes a YAML file and a secret file on the server and runs `keelgate apply`. The console shows both and can change neither. Claude Code, Codex and OpenCode have no model until a provider exists, so an install cannot run an agent until someone has worked on the server.

Connecting GitHub also needs a GitHub App. The admin creates it by hand, copies the App ID, the installation ID, the private key, the webhook secret and the client secret, and then sets the webhook URL that keelgate prints after the apply.

The Setup page explains the CLIs with text to copy in several steps and a placeholder for the key. It prints the API address as `api.<host>`. An install whose API has another address shows commands that do not work.

### User Pain Points

*   **Server access for a daily task:** Adding or rotating an API key needs SSH and a file.
*   **Late feedback:** A wrong key shows only after the apply, on another page.
*   **GitHub by hand:** Six values are copied between two systems, and one wrong value stops the webhooks without a message.
*   **Setup that does not finish:** The Setup page does not create the key it asks for, and its address can be wrong.

---

## Goals and Objectives

### Primary Goals

1.  An admin adds, tests, edits, disables and deletes a model provider and rotates its key in the console.
2.  An admin connects a GitHub organization or account in the console by creating a GitHub App from a button.
3.  A person creates a key and gets one command per CLI that connects it.
4.  The public API address of an install is a setting.
5.  Credentials are encrypted at rest, can be written and replaced, and are never returned.
6.  Files stay a full alternative for both kinds.

### Factory Value

*   **Agent effectiveness:** An agent has models and GitHub access as soon as an admin has finished two forms.
*   **Repeatability:** A new install reaches its first agent run with the same steps every time. A team that wants reviewed configuration keeps using files.
*   **Factory management:** One place shows every provider and integration, where each is managed, and whether it works. Every change records who made it.

### Success Metrics

*   A new admin goes from sign-in to a completed Claude Code run with a browser only.

### Non-Goals

*   Creating Slack, Plane, GitLab or Atlassian integrations in the console.
*   Bedrock, Vertex AI and Azure providers in the console. They stay in files.
*   GitHub Enterprise Server in the console. It stays in files.
*   Taking over an item declared in a file, or turning a console item into a file.
*   A provider that belongs to one tenant. Providers serve every tenant, as they do today.
*   Translating Anthropic Messages into the OpenAI APIs.

---

## User Stories

### US-001: Add a model provider

**As a** platform admin,  
**I want to** add Anthropic, OpenAI or an OpenAI-compatible endpoint with its API key,  
**So that** agents and people have models to use.

**Acceptance Criteria:**

- [ ] Model Gateway > Catalog > Providers has an "Add provider" button for people who hold `platform:catalog:write`.
- [ ] Anthropic and OpenAI need a name and a key. OpenAI-compatible also needs an address and the APIs it serves.
- [ ] "Test connection" answers within 15 seconds, before anything is saved, and says which of these happened: it works and how many models it found, the key was refused, the address was not reached, the address is not allowed, or the endpoint has no model list.
- [ ] After saving, the admin chooses the models to offer. The chosen models are in the catalog and can be called at once, with no restart.
- [ ] Each model shows which of Claude Code, Codex and OpenCode it works with, before it is chosen.
- [ ] A model without a known price is marked, because its use does not count against budgets.

### US-002: Change a provider

**As a** platform admin,  
**I want to** edit, rotate, disable and delete a provider,  
**So that** I can react to a leaked key or a change of vendor.

**Acceptance Criteria:**

- [ ] The key can be replaced and cannot be read. The console shows only when it was last changed.
- [ ] A new key can be tested before it replaces the old one.
- [ ] Changing the address needs the key again.
- [ ] A disabled provider gets no requests and keeps its settings.
- [ ] Deleting a provider that a catalog model still uses is refused, and the models are named.
- [ ] A provider declared in a file is marked "Managed in files" and has no edit actions.

### US-003: Connect GitHub

**As a** tenant admin,  
**I want to** connect a GitHub organization with a button,  
**So that** events start agents and agents can work on repositories.

**Acceptance Criteria:**

- [ ] Integrations has a "Connect GitHub" button for people who hold `platform:integrations:write`.
- [ ] The person chooses an organization or their own account, confirms the App on GitHub, chooses repositories on GitHub, and returns to keelgate.
- [ ] The App ID, installation ID, private key, webhook secret and client secret are never typed or shown.
- [ ] Back in keelgate, the integration shows its state until it is ready. Triggers, agent access and GitHub tools then work as they do for a declared one.
- [ ] If an organization owner must approve the installation, the page says so, and the setup can be continued later.
- [ ] A setup that was left half-way can be continued or cancelled.
- [ ] Disconnecting removes the credentials from keelgate and links to the App on GitHub, which the person deletes there.
- [ ] An integration declared in a file is marked "Managed in files" and has no edit actions.

### US-004: Connect a CLI

**As a** person who uses a coding CLI,  
**I want** one command that connects it,  
**So that** I do not edit configuration by hand.

**Acceptance Criteria:**

- [ ] Setup asks for the CLI, the system (macOS or Linux, Windows) and the model, creates a key and shows one command.
- [ ] The command contains the key and is shown once. After the page is left, a new key is needed.
- [ ] The command changes nothing when it would overwrite a setting that is already there. It says what to add instead.
- [ ] Only models that work with the chosen CLI are offered.
- [ ] The page shows when the first request with that key has arrived.

### US-005: Set the public API address

**As an** operator,  
**I want to** say which address the API has,  
**So that** commands, webhook URLs and MCP addresses are right on my install.

**Acceptance Criteria:**

- [ ] One setting of the install names the API host. Without it, the address is `api.<host>` as today.
- [ ] The Setup page, webhook URLs, MCP addresses, the GitHub App and OAuth metadata all use it.

### US-006: See what changed

**As a** platform admin,  
**I want** every change of a provider or integration recorded,  
**So that** I can see who changed what.

**Acceptance Criteria:**

- [ ] Create, edit, key rotation, enable, disable and delete each record an event with the person and the changed fields.
- [ ] No event, log line, API response or page contains a credential or a part of one.

---

## Scope

### In Scope

*   The three parts ship as three pull requests, in this order: model providers, GitHub, CLI setup with the API address.
*   A new scope `platform:integrations:write`, which only `platform-admin` holds by default.
*   One new secret of the install, the key that encrypts credentials.
*   Guides for an admin who uses the browser and for one who uses files.

### Out of Scope

*   Rotating the encryption key of an install.
*   Deleting the App registration on GitHub. GitHub offers no API for it.

---

## Requirements

### Security

*   Credentials are encrypted at rest with a key that is not in the database.
*   A provider address from the console is reached only when it is public, so that a person with catalog access cannot make the gateway call internal systems. An operator can allow private addresses for a model server on their own network.
*   A stored key is only ever sent to the address it was saved with.
*   The return from GitHub is accepted only for the person and tenant that started it, once, within an hour.

### Reliability

*   A change reaches the gateway within 15 seconds on every replica, with no restart.
*   Running `keelgate apply` never changes or removes an item made in the console, and the console never changes a declared one.

---

## Risks and Mitigations

| Risk | Mitigation |
| --- | --- |
| The encryption key is lost. | Credentials cannot be recovered. The items stay, are marked as needing a new key, and each key is entered again. The deployment guide says to back the key up with the database. |
| An OpenAI model is expected to work in Claude Code. | OpenAI does not serve the API that Claude Code uses, and keelgate does not translate it. The console says so for each model. |
| GitHub cannot reach the install. | GitHub refuses an App whose webhook address is not public. The page says that the API address must be reachable from the internet before the person leaves for GitHub. |
| A command with a key stays in the shell history. | The page says so, the key can be revoked from the same page, and it has an expiry date. |
