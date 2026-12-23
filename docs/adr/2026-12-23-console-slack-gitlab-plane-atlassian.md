# Connect Slack, GitLab, Plane and Atlassian in the Console

**Status:** Accepted  
**Date:** 2026-12-23  
**Deciders:** khuonghung  
**Technical Story:** Part 6 of [Console Administration](../prd/console-administration.md) (US-003)

---

## Context

GitHub can be connected in the console ([Console Setup](2026-12-23-console-setup.md), section 6). The other four providers still need a file. Their `Integration` resource, projection, events, tools and account linking exist and do not change here.

GitHub creates its App from a manifest and gives every value back. None of the other four does that completely:

| Provider | What a person must do there | What keelgate needs back |
| --- | --- | --- |
| Slack | Create an app, which Slack can do from a manifest in a link, and install it | Signing secret, bot token, client id and secret |
| GitLab | Create a service account token and a webhook with a signing token | Group, token, signing token |
| Plane | Create a workspace token and a webhook | Workspace, token, webhook secret |
| Atlassian | Create a service account key and a Jira webhook, and allow API tokens for the MCP server | Site, key, webhook secret |

Each webhook needs keelgate's address, and that address holds the id of the integration's event source. So the id must exist before the form is complete, as with GitHub.

This decision touches *How does it connect?* only.

### Goals

*   A form for each provider with the steps in the other system, the values to copy there, and a field for each value to bring back.
*   Every credential is tested against the provider before it is saved.
*   After saving, the page shows whether the first event has arrived.

### Non-Goals

*   Signing in to the provider to create these things for the person. Slack's and GitLab's APIs for that need a token that can do far more than the integration.
*   New features of a provider.

---

## Decision

### 1. One setup for every provider

The table `integration_setups` gains the column `provider`. A setup is started with a name and a provider, and its answer holds the setup id, the webhook address and the callback address for account linking. It is kept for seven days and listed with the unfinished GitHub setups, and only the person who started it can finish it. The id becomes the id of the integration and of its event source.

`POST /api/v1/integrations/{provider}/setups` starts it and `POST /api/v1/integrations/{provider}/setups/{id}/finish` takes the form. A credential typed into an unfinished form is not stored: until the finish succeeds it exists in the browser only.

### 2. Test before saving

`finish` calls the provider with the values it got, and saves only when all checks pass. The answer names the field that failed.

| Provider | Check | What keelgate takes from the answer |
| --- | --- | --- |
| Slack | `auth.test` with the bot token; the token's scopes from the answer's header | Workspace id and name |
| GitLab | The token's own record, its scopes and expiry, and the group | The group's full path |
| Plane | The workspace members | Nothing |
| Atlassian | `/_edge/tenant_info` of the site, then a read of Jira through the API gateway with the key | Cloud id |

*   A person therefore never enters a workspace id or a cloud id.
*   A missing scope that only a feature needs, such as `reactions:write`, is a warning and the integration is saved. One that the integration cannot work without is an error.
*   A webhook secret cannot be tested before the first event. The form checks its form: GitLab's begins with `whsec_`, and Slack's is 32 hexadecimal characters.
*   Client id and secret of account linking are optional and are tested by the first person who links an account.
*   A self-hosted GitLab or Plane has an address field. Public addresses are called; a private one needs `KEELGATE_ENDPOINTS_ALLOW_PRIVATE`, as for a connection and an MCP server added in the console. Every later caller of a console integration holds that rule: the egress gateway, the tool gateway and, for account linking, identity. A declared integration stays public only. Loopback, link-local, metadata addresses and keelgate's own networks are refused either way.

### 3. Slack

The form opens `https://api.slack.com/apps?new_app=1&manifest_json=…` with a manifest that holds the name, the bot scopes for all six tools and for run state, the user scope for account linking, the events `app_mention` and `message.im`, the webhook address and the callback address. The manifest holds no secret.

Slack asks the person to verify the webhook address after the app exists. Our endpoint answers that request only once the integration is saved, because it checks the signature. So the last step, after saving, is "Verify the address in Slack", and the page waits for it.

### 4. The first event

The integration page shows "Waiting for the first event" with the webhook address until the event source has received one, and then the time of the last. A refused delivery shows its reason, which the source already records. Slack's verification counts as one.

### 5. Changing and disconnecting

As for GitHub: each credential can be replaced after the same test, the display name, tools, feedback and account linking can be changed, and a disconnect lists the agents and triggers that use it. The workspace, group or site cannot be changed: that is another integration.

### 6. Tool credentials

GitLab, Plane and Atlassian send their token to the MCP server as a header. This needs the tool gateway to open sealed files, which [Console Connections, MCP Servers and OAuth Clients](2026-12-23-console-connections-tools-and-clients.md) brings. Part 6 is therefore built after part 5.

---

## Alternatives

*   **Install Slack through OAuth.** Slack then returns the bot token, but the client secret and signing secret must be copied first, so it saves one of four values and adds a redirect that can fail.
*   **Save first, test later.** A wrong token would show as an integration that is "connecting" and never works.
*   **Create the GitLab webhook with the token.** The service account would need the Maintainer or Owner role for one call. The guide asks for Developer.

---

## Implementation

1.  The `provider` column, the setup and finish routes, the four checks as methods of the existing clients.
2.  The forms, with the steps as data for each provider, and the first event on the integration page.
3.  The guide, with the console first for each provider.

---

## Validation

*   Each check runs against a stand-in server: a good token, a refused one, a missing scope, another workspace, a slow and a broken answer.
*   The tests that search answers, logs, events and registry files for credentials cover all four providers.
*   The Slack manifest is compared with the scopes and events that the code uses, so that a new tool without its scope fails a test.
*   A run against the real systems is a manual check by someone with accounts there.

---

## Consequences

### Positive

*   All five providers are connected in the same place and in the same way.
*   Ids are read from the provider, so a wrong one cannot be saved.

### Negative

*   The steps describe pages of other companies and go out of date. They are kept as data in one file for each provider, and the guide links to the provider's own page.

### Neutral

*   The declared `Integration` does not change.

---

## Related Decisions

*   [Console Setup](2026-12-23-console-setup.md): the setup of GitHub and the storage.
*   [Integrations: Contract and Projection](2026-12-01-integrations-contract-and-projection.md): what each provider brings.
