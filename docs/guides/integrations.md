# Connect GitHub, Slack, Plane, GitLab and Atlassian

An `Integration` connects a tenant to one GitHub organization, one Slack workspace, one Plane workspace, one GitLab group or one Atlassian Cloud site. From one file keelgate creates what the system supports, and links a person's account there to their keelgate account.

| Integration | Trigger source for | Connection to | Tools |
| --- | --- | --- | --- |
| GitHub | The organization's events | GitHub's API and git | GitHub's MCP server |
| Slack | Mentions and direct messages | None that agents use. It holds the bot token. | keelgate's [Slack MCP server](#give-agents-slack-tools) |
| Plane | Work item and comment events | The Plane API | Plane's MCP server |
| GitLab | Issue, merge request, comment and push events | The GitLab API and git | GitLab's MCP server |
| Atlassian | Jira issue and comment events | Jira and Confluence | Atlassian's MCP server |

GitHub, Slack, Plane, GitLab and Atlassian are available only as integrations. A `TriggerSource` with the provider `github`, `slack`, `plane`, `gitlab` or `atlassian`, and a `Connection` with the adapter `github_app` or `slack_bot`, exist only as parts of an `Integration`. The API, the console and `keelgate apply` refuse one declared on its own.

The following guide assumes keelgate is installed and your tenant exists. See [Tenants](tenants.md) to create one.

## Connect GitHub in the console

You can connect GitHub without a file. keelgate creates the GitHub App for you, so no value is copied by hand. GitHub Enterprise Server is [declared in a file](#declare-a-github-integration).

You need `platform:integrations:write`, which only `platform-admin` holds among the built-in roles, and a tenant whose `apiAuthoring` is not `Disabled`. GitHub must be able to reach `https://api.<host>`, or it refuses the App.

1. Open **Integrations**, select **Connect** and then **GitHub**.
2. Enter a name and choose an organization or your own account. Read the permissions the App asks for.
3. Confirm the App on GitHub.
4. Choose the repositories and install the App.

GitHub returns you to keelgate, which shows the integration as connecting until it is ready, a few seconds later. When an organization owner has to approve the installation, the page says so. Select **Check again** after the approval. An unfinished setup is listed on the Integrations page for seven days, where you can continue or cancel it.

On the integration's page you can change its display name, tools, feedback and account linking, and replace the private key or the webhook secret with one made on GitHub. **Disconnect** removes the integration and its credentials from keelgate. The App stays registered on GitHub until you delete it there.

## Connect Slack, GitLab, Plane or Atlassian in the console

You need the same permission as [for GitHub](#connect-github-in-the-console). Open **Integrations**, select **Connect**, choose the provider and enter a name. The page then shows the webhook address and the callback address to copy. keelgate tests what you bring back with the provider and saves nothing until it passes. Your entries are kept only in the browser until then. An unfinished setup is listed on the Integrations page for seven days, and only the person who started it can finish it.

Client id and secret of account linking are optional for each provider, and are tested by the first person who links an account.

### Slack

1. Create the app with the link the page shows. It opens Slack with a manifest that holds the name, the scopes, the events and both addresses. Install the app in your workspace.
2. Copy back the **Signing Secret** and the **Bot User OAuth Token** (`xoxb-`), and for account linking the client id and client secret.
3. After saving, open **Event Subscriptions** in the Slack app and verify the request URL. Slack can do this only now, because keelgate checks the signature of the request.

The token must have `app_mentions:read`, `chat:write` and `im:history`. keelgate saves the integration without any other scope of the manifest and names what is missing: each is a tool or [run state on Slack](#show-run-state-on-slack).

### GitLab

1. Create the [service account and its token](#declare-a-gitlab-integration) and, for account linking, an OAuth application whose redirect URI is the callback address.
2. Create the webhooks with the webhook address and a signing token (`whsec_`).
3. Copy back the group's full path, the token and the signing token. For a self-managed GitLab, enter its address too.

keelgate reads the token's own record, its scopes and expiry, and the group. The token needs `api` or `read_api`. keelgate names a missing `api`, `read_repository`, `write_repository` or `mcp`, and does not check the permissions of a fine-grained token.

### Plane

1. Create a workspace API token, and a workspace webhook with the webhook address. For account linking, create an OAuth app whose redirect URI is the callback address.
2. Copy back the workspace slug, the token and the webhook secret. For a self-hosted Plane, enter its address too. Turn tools off for the Community Edition, which has no MCP server.

### Atlassian

1. [Set up the service account](#declare-an-atlassian-integration) and allow API token authentication for the MCP server.
2. Create a Jira webhook with the webhook address and a secret of 16 characters or more. For account linking, create an OAuth 2.0 (3LO) app whose callback URL is the callback address.
3. Copy back the site, the API key and the webhook secret. keelgate reads the site's cloud id itself.

The key needs `read:jira-work`. With account linking, keelgate names a missing `read:jira-user`. It cannot check the other scopes.

### After saving

The integration's page shows **Waiting for the first event** until a delivery arrives, then the time of the last one, or why the last one was refused. You can replace each credential after the same test, and change the display name, tools, feedback and account linking. The workspace, group, site and address cannot change: connect another integration for another one. keelgate has one connection per host, so a tenant has one integration for each of GitLab, Plane and Atlassian on the same host.

### A self-hosted system on a private address

The address of a self-hosted GitLab or Plane is an `https` URL with a host name such as `git.example.org`. An IP address and a name under `.local`, `.internal`, `.svc` or `.localhost` are refused. If the name resolves to a private address, set `KEELGATE_ENDPOINTS_ALLOW_PRIVATE=true` in `.env`. The check of the form, agents' requests and git, the tools and account linking then reach it. Loopback, link-local and keelgate's own networks stay refused, so a private network that overlaps one of the bundle's networks cannot be used. The setting does not apply to an integration declared in a file.

### Console and file integrations

Both work the same way once they run. Each is changed only where it was created:

- `keelgate apply` never changes or prunes an integration added in the console, and the console shows a declared one read-only.
- A name is used once in a tenant. `keelgate apply` refuses an `Integration`, `Connection` or `MCPServer` with the name of a console integration, and the console refuses a name that a file holds. The same applies to a second GitHub integration for one `owner`.
- When a tenant is suspended or removed, its console integrations are withdrawn and their webhooks answer `404`. The triggers on them stay. All of it returns with the tenant.
- A declared `Agent` or `Trigger` cannot refer to a console integration. Create the agents and triggers that use one in the console.

The `config-sync` service of the bundle writes console integrations to the registry. If one stays in the connecting state, read its log with `docker compose logs config-sync`.

## Name an integration

The integration's trigger source, connection and MCP server take its name. Agent grants and tool scopes use that name, such as `connection:<name>:contents:read` and `mcp:<name>:<tool>:use`. Name a GitHub integration after its organization, such as `github-example-org`, a Slack integration after its workspace, such as `slack-engineering`, a Plane integration after its workspace, such as `plane-example`, a GitLab integration after its group, such as `gitlab-example-org`, and an Atlassian integration after its site, such as `atlassian-example-org`.

## Store the credentials

An integration names its credentials as `{ name, key }` pairs. `name` is a Secret of the tenant and `key` is one value in it. Keep all credentials of one integration in one Secret with the integration's name. As files, the Secret of the GitHub integration below is:

```
/etc/keelgate/secrets/keelgate-tenant-example/github-example-org/
├── private-key.pem
├── webhook-secret
└── client-secret
```

[Give a resource a secret](declarative-resources.md#give-a-resource-a-secret) describes the layout, how to name the folder, and the other way to supply a value.

## Apply an integration

Put the `Integration` in the [declared directory](declarative-resources.md#where-the-files-live) and apply it:

```powershell
docker compose run --rm config apply /etc/keelgate/declared
```

Then read its webhook path:

```bash
curl -s -H "Authorization: Bearer $TOKEN" https://api.<host>/api/v1/integrations/github-example-org | jq -r .webhook_path
```

The outside system needs two URLs:

- **Webhook URL:** `https://api.<host>` followed by the webhook path, such as `https://api.<host>/api/v1/webhooks/<source id>`. The trigger wizard in the console shows the same URL.
- **Callback URL:** `https://<host>/api/integration-links/callback`, for account linking. It is `integrationLinks.callbackURL` in `config/internal.identity.yaml` of the bundle.

## Declare a GitHub integration

Create a GitHub App in your organization and install it. [Store](#store-the-credentials) its private key, webhook secret and OAuth client secret.

```yaml
apiVersion: keelgate.evoelsewhere.asia/v1alpha1
kind: Integration
metadata:
  name: github-example-org
spec:
  provider: github
  github:
    appId: "123456"
    installationId: 7890123
    owner: example-org
    privateKeyRef: { name: github-example-org, key: private-key.pem }
    webhookSecretRef: { name: github-example-org, key: webhook-secret }
    permissions:
      contents: write
      pull_requests: write
  accountLinking:
    clientId: Iv1.0123456789abcdef
    clientSecretRef: { name: github-example-org, key: client-secret }
```

- **`github.appId`:** the App's ID, as a string.
- **`github.installationId`:** the installation on your organization.
- **`github.owner`:** the organization or user the App is installed on. keelgate rejects requests addressed to any other owner.
- **`github.privateKeyRef`:** the App's private key in PEM.
- **`github.webhookSecretRef`:** the App's webhook secret that keelgate verifies every delivery with.
- **`github.permissions`:** an optional ceiling on what a token minted for an agent can do.
- **`accountLinking`:** the App's OAuth client. Leave the block out to turn account linking off.
- **`tools.enabled`:** set `false` to provide no MCP server.
- **`feedback.enabled`:** set `false` to write no run state back to GitHub. See [Show run state on GitHub](#show-run-state-on-github).
- **`displayName`:** the account label the console shows, `github.owner` by default.

Set the App's webhook URL and callback URL to the two URLs under [Apply an integration](#apply-an-integration).

The GitHub MCP server is GitHub's hosted server at `https://api.githubcopilot.com/mcp/x/all`. It lists every toolset, and an agent calls only the tools it is granted. keelgate sends it a token minted from the integration's own GitHub App. The token carries no user, and tools that act for a user do not work under it. Set `endpoints.mcp` to use another server, such as one you run for GitHub Enterprise Server.

A tenant can declare one GitHub integration for each organization. A request to GitHub uses the connection of the integration whose `owner` the request names. The connection of a second GitHub integration with the same `owner` is refused.

## Declare a Slack integration

You can also [connect Slack in the console](#slack). To declare it, create a Slack app in your workspace and subscribe it to the `app_mention` and `message.im` events. [Store](#store-the-credentials) its signing secret, bot token and OAuth client secret.

```yaml
apiVersion: keelgate.evoelsewhere.asia/v1alpha1
kind: Integration
metadata:
  name: slack-engineering
spec:
  provider: slack
  displayName: Engineering
  slack:
    teamId: T04E8R1LP
    signingSecretRef: { name: slack-engineering, key: signing-secret }
    botTokenRef: { name: slack-engineering, key: bot-token }
  accountLinking:
    clientId: "4012345678.5012345678"
    clientSecretRef: { name: slack-engineering, key: client-secret }
    emailMatching: true
```

- **`displayName`:** the workspace name the console shows. A Slack integration requires it.
- **`slack.teamId`:** the workspace ID.
- **`slack.signingSecretRef`:** the app's signing secret that keelgate verifies every request with.
- **`slack.botTokenRef`:** the app's bot token. The integration's connection holds it, agents call Slack tools with it, keelgate reads the name of an unmatched Slack sender with it, and `accountLinking.emailMatching` requires it.
- **`accountLinking`:** the app's OAuth client. Add `users:read` under the app's user token scopes. A person who links grants it, and keelgate reads their Slack name with it and then discards the token.
- **`accountLinking.emailMatching`:** set `true` to match a Slack sender to the keelgate user with the same verified email.
- **`endpoints.mcp`:** another MCP server for Slack tools, used in place of keelgate's own. Set its credential under `tools.auth.headers`, in the shape [Register an MCP server](register-mcp-server.md#servers-that-need-a-credential) describes.
- **`feedback.enabled`:** `false` turns off [run state on Slack](#show-run-state-on-slack).

The app's Events API request URL and its redirect URL take the same two values as a GitHub App's webhook URL and callback URL.

### Give agents Slack tools

keelgate runs its own Slack MCP server, the `slack-mcp` service. The tool gateway sends it the integration's bot token on each call, and the server stores no token. An integration with `slack.botTokenRef` gets its tools. One without it provides none.

The bundle names the server's address in two places, and they must be equal: `KEELGATE_CONFIG_PLATFORM_MCP` of the `config` service in `compose.yaml`, and `registry.platformEndpoints` in `config/cmd.tool-gateway.yaml`. Change both if you run the server elsewhere.

The server has six tools: `conversations_add_message`, `conversations_replies`, `conversations_history`, `reactions_add`, `users_search` and `channels_list`.

- For events, give the bot token `app_mentions:read` and `im:history`.
- Give the bot token these scopes for all six tools: `chat:write`, `channels:history`, `groups:history`, `im:history`, `mpim:history`, `reactions:write`, `users:read`, `users:read.email`, `channels:read`, `groups:read`, `im:read` and `mpim:read`.
- The bot reads and posts only in the channels it is a member of.
- A tool takes a channel ID such as `C0123456789`. `channels_list` finds the ID of a channel by its name.

## Declare a Plane integration

You can also [connect Plane in the console](#plane). To declare it, create a workspace API token in Plane and a workspace webhook under **Workspace settings > Webhooks**. [Store](#store-the-credentials) the token, the webhook's secret and, for account linking, the OAuth app's client secret.

```yaml
apiVersion: keelgate.evoelsewhere.asia/v1alpha1
kind: Integration
metadata:
  name: plane-example
spec:
  provider: plane
  plane:
    workspaceSlug: example
    apiTokenRef: { name: plane-example, key: api-token }
    webhookSecretRef: { name: plane-example, key: webhook-secret }
  accountLinking:
    clientId: plane-client-id
    clientSecretRef: { name: plane-example, key: client-secret }
```

- **`plane.workspaceSlug`:** the workspace's slug in its Plane URLs.
- **`plane.apiTokenRef`:** the workspace API token. Agents call the Plane API with it as `X-API-Key`, the tool gateway sends it to Plane's MCP server, and keelgate reads workspace members with it.
- **`plane.webhookSecretRef`:** the secret Plane shows for the workspace webhook. keelgate verifies every delivery with it.
- **`accountLinking`:** the client of a Plane OAuth app that has the scope `profile:read`. Plane does not offer `emailMatching`.
- **`endpoints.api`:** the origin of a self-hosted Plane with no path (e.g. `https://plane.example.org`).
- **`displayName`:** defaults to `plane.workspaceSlug`.

Set the Plane webhook's URL and the OAuth app's redirect URI as for a GitHub App.

The Plane MCP server is Plane's hosted server at `https://mcp.plane.so/http/api-key/mcp`, or `<endpoints.api>/mcp/http/api-key/mcp` on a self-hosted Commercial Edition. The tool gateway sends it the token as `Authorization: Bearer` and the slug as `x-workspace-slug`. Community Edition has no MCP server and no OAuth apps: set `tools.enabled: false` and leave out `accountLinking`.

- keelgate deduplicates a delivery by the body's `event_id`. A Plane retry starts no second run.
- A run started from a work item or comment event links the work item by its key, such as `FAC-161`. keelgate reads the project identifier with the workspace token when the integration declares `accountLinking`, and labels the link `Plane work item <number>` otherwise.
- keelgate reads the sender of a work item event from `data.created_by_id` or `data.updated_by_id`, and of a new comment from `data.comment.actor_id`. A comment update or delete has no sender. With `accountLinking`, it reads an unmatched sender's name from the workspace members.
- The workspace token acts as the Plane user who created it. Changes an agent makes through it appear in Plane under that user.
- Declare one integration for each tenant that uses a workspace. Each integration needs its own Plane webhook.

## Declare a GitLab integration

You can also [connect GitLab in the console](#gitlab). A GitLab integration connects one group on GitLab.com or a self-managed GitLab 19.5 or later. Create a service account in the group and give it a role such as Developer. Then create a personal access token for it of one of two kinds:

- **Legacy token:** the scopes `api`, `read_repository`, `write_repository` and `mcp`. GitLab.com offers only this kind for a group service account, and its token form does not show `mcp`. A group Owner creates the token through the API:

  ```bash
  curl -X POST -H "PRIVATE-TOKEN: <owner token>" \
    "https://gitlab.com/api/v4/groups/<group id>/service_accounts/<user id>/personal_access_tokens" \
    --data "name=keelgate" --data "expires_at=2027-12-01" \
    --data "scopes[]=api" --data "scopes[]=read_repository" --data "scopes[]=write_repository" --data "scopes[]=mcp"
  ```

- **Fine-grained token:** the MCP tool Execute permission, Member Read, and the repository, merge request and work item permissions agents need. On self-managed GitLab an administrator creates it through `POST /api/v4/users/:id/personal_access_tokens` with `granular_scopes`.

[Store](#store-the-credentials) the token, the webhook signing token and the OAuth application's secret.

```yaml
apiVersion: keelgate.evoelsewhere.asia/v1alpha1
kind: Integration
metadata:
  name: gitlab-example-org
spec:
  provider: gitlab
  gitlab:
    group: example-org/platform
    tokenRef: { name: gitlab-example-org, key: token }
    webhookSecretRef: { name: gitlab-example-org, key: webhook-secret }
  accountLinking:
    clientId: gitlab-application-id
    clientSecretRef: { name: gitlab-example-org, key: client-secret }
```

- **`gitlab.group`:** the group's full path. Events from projects in the group and its subgroups start runs.
- **`gitlab.tokenRef`:** the service account's token. Agents call the GitLab API and git with it, the tool gateway sends it to GitLab's MCP server, and keelgate checks group membership with it.
- **`gitlab.webhookSecretRef`:** the `whsec_` signing token that keelgate verifies every delivery's Standard Webhooks signature with.
- **`gitlab.mcpToolsets`:** the MCP toolsets agents get. The default is `core`, `merge_requests`, `work_items`, `repository` and `ci`.
- **`accountLinking`:** the client of a GitLab OAuth application with the scope `read_user`. GitLab does not offer `emailMatching`.
- **`endpoints.api`:** the origin of a self-managed GitLab with no path (e.g. `https://gitlab.example.org`).
- **`displayName`:** defaults to `gitlab.group`.

Point each webhook at the trigger source's URL, set the `whsec_` signing token on it, and enable issue, merge request, comment and push events. A Premium or Ultimate group uses one group webhook. A Free group, and GitLab CE, set the same signing token on a webhook in each project, in the webhook form or through the API. keelgate refuses a delivery that carries only a secret token.

The OAuth application's redirect URI is the one a GitHub App uses. The tool gateway sends the token as `Authorization: Bearer` to the GitLab MCP server at `<endpoints.api origin>/api/v4/mcp` or `https://gitlab.com/api/v4/mcp`.

- A GitLab retry carries the same `webhook-id` or `Idempotency-Key` and starts no second run.
- keelgate refuses a delivery whose project or group path is outside the group, and the source records the reason. A group webhook's member events name no full path and are accepted under their `event_name`, such as `user_add_to_group`. Any other payload without a path is refused.
- A trigger listens for `issue`, `merge_request`, `note` or `push`. A confidential issue arrives as `confidential_issue` and a comment on one as `confidential_note`.
- A run started from an issue, a merge request or a comment on either links it by its reference, such as `example-org/platform!12` or `example-org/platform#7`.
- The sender is the GitLab user in the payload. Its name is the username.
- An agent clones and fetches with a `read` grant on the connection and pushes with `write`. Git requests carry the token as HTTP Basic.
- Changes an agent makes through the token appear in GitLab under the service account.
- The token expires on the date set in GitLab. Rotate it in GitLab, update the stored value and run `keelgate apply`.

## Declare an Atlassian integration

You can also [connect Atlassian in the console](#atlassian). An Atlassian integration connects one Atlassian Cloud site, and a tenant connects at most one site. Set it up in Atlassian:

1.  Create a service account under **Directory > Service accounts** in Atlassian Administration and give it access to Jira and Confluence on the site. Create an API key for it with these scopes:
    - `read:jira-work` and `write:jira-work` for agent calls to the Jira REST API.
    - `read:jira:agent-interface`, `search:jira:agent-interface`, `write:jira:agent-interface`, `read:confluence:agent-interface`, `search:confluence:agent-interface`, `write:confluence:agent-interface` and `search:rovo:agent-interface` for the MCP tools.
    - `read:jira-user` for account linking. Account linking also needs the Jira global permission **Browse users and groups** for the service account.
2.  In Atlassian Administration, open **Connectors > Atlassian MCP server**, and on the **Authentication** tab turn on **Allow API token authentication**. Without it, the MCP server lists its tools and refuses every tool call.
3.  Create a Jira webhook with a secret for issue and comment events under **Jira settings > System > WebHooks**.
4.  For account linking, create an OAuth 2.0 (3LO) app in the Atlassian developer console with the User Identity API scope `read:me`, and turn on sharing under **Distribution**.

Find the site's cloud id at `https://<site>/_edge/tenant_info`. [Store](#store-the-credentials) the API key, the webhook secret and the app's secret.

```yaml
apiVersion: keelgate.evoelsewhere.asia/v1alpha1
kind: Integration
metadata:
  name: atlassian-example-org
spec:
  provider: atlassian
  atlassian:
    site: example-org.atlassian.net
    cloudId: 0b6c1a52-7f0e-4c0b-9a55-0c0a4f1f2a11
    apiKeyRef: { name: atlassian-example-org, key: api-key }
    webhookSecretRef: { name: atlassian-example-org, key: webhook-secret }
  accountLinking:
    clientId: atlassian-client-id
    clientSecretRef: { name: atlassian-example-org, key: client-secret }
```

- **`atlassian.site`:** the site's host.
- **`atlassian.cloudId`:** the site's cloud id.
- **`atlassian.apiKeyRef`:** the service account's API key. Agents call `api.atlassian.com` with it, the tool gateway sends it to the Rovo MCP server, and keelgate checks a linked person's site access with it.
- **`atlassian.webhookSecretRef`:** the secret set on the Jira webhook. keelgate verifies every delivery's `X-Hub-Signature` with it.
- **`accountLinking`:** the client of the 3LO app. An Atlassian integration refuses `emailMatching`.
- **`endpoints.mcp`:** the one endpoint an Atlassian integration lets you override.
- **`displayName`:** defaults to `atlassian.site`.

Point the webhook at the trigger source's URL. The 3LO app's callback URL is the one a GitHub App uses. The tool gateway sends the key as `Authorization: Bearer` to `https://mcp.atlassian.com/v2/mcp?tools=all`. That endpoint lists every tool the key's scopes allow.

- A Jira retry carries the same `X-Atlassian-Webhook-Identifier` and starts no second run.
- keelgate refuses a delivery whose `self` URLs name another site, and the source records the reason.
- A trigger listens for `jira:issue_created`, `jira:issue_updated`, `jira:issue_deleted`, `comment_created`, `comment_updated` or `comment_deleted`.
- An issue or comment change made by an app, such as Automation for Jira or the service account, or by a service desk customer starts no run. A `comment_deleted` event names no actor and starts runs whoever deleted the comment.
- Events outside these six, such as worklog events, start no run.
- A run started from an issue or comment event links the issue by its key, such as `KEELGATE-12`.
- The sender is the Atlassian account in the payload: the actor of an issue event and the editor or author of a comment.
- Agents call Jira at `https://api.atlassian.com/ex/jira/<cloudId>/rest/api/3/...`, where a `read` grant allows `GET` and `HEAD`. Search with `GET /rest/api/3/search/jql`.
- Changes an agent makes through the key appear in Atlassian under the service account.
- keelgate does not check the `cloudId` an agent sends. A service account with access to several sites lets agents reach each of them.
- The key expires on the date set in Atlassian. Rotate it in Atlassian, update the stored value and run `keelgate apply`.

## Override endpoints

`spec.endpoints` points an integration at a self-hosted, enterprise or data-residency system. Every field is optional:

- **`endpoints.api`:** the base URL of the system's API. keelgate mints installation tokens and reads a person's account there. The defaults are `https://api.github.com`, `https://slack.com/api`, `https://api.plane.so` and `https://gitlab.com`.
- **`endpoints.oauthAuthorize`:** the sign-in page a person is sent to when they link an account. The defaults are `https://github.com/login/oauth/authorize`, `https://slack.com/oauth/v2/authorize`, `<Plane API origin>/auth/o/authorize-app/` and `<GitLab origin>/oauth/authorize`.
- **`endpoints.oauthToken`:** the endpoint that exchanges the sign-in code. The defaults are `https://github.com/login/oauth/access_token`, `https://slack.com/api/oauth.v2.access`, `<Plane API origin>/auth/o/token/` and `<GitLab origin>/oauth/token`.
- **`endpoints.mcp`:** the MCP server endpoint. A GitHub or Slack integration that sets `endpoints.api` and no `endpoints.mcp` provides no MCP server. A Plane integration uses `<endpoints.api origin>/mcp/http/api-key/mcp`, and a GitLab integration `<endpoints.api origin>/api/v4/mcp`. A declared `endpoints.mcp` has no query string.

A value is an `https` URL. Its host name must resolve to a public address. keelgate refuses to call a private one for a declared integration. See [A self-hosted system on a private address](#a-self-hosted-system-on-a-private-address) for the console.

## Start runs from its events

A `Trigger` names the integration in `spec.integration`:

```yaml
apiVersion: keelgate.evoelsewhere.asia/v1alpha1
kind: Trigger
metadata:
  name: review-on-pr
spec:
  integration: github-example-org
  eventType: pull_request
  match:
    action: [opened, synchronize]
  agent: code-reviewer
  promptTemplate: "Review {{ pull_request.html_url }}"
```

A webhook trigger sets exactly one of `integration` and `source`. A trigger on a Slack integration listens for the `mention` and `direct_message` events. A trigger on a Plane integration listens for an event such as `workitem.updated` or `workitem.comment.created`. A trigger on a GitLab integration listens for an event such as `note` or `merge_request`, and one on an Atlassian integration for an event such as `comment_created`. In the console, the trigger wizard lists the integration's source beside the other sources. See [Create a trigger](create-a-trigger.md) for filters, prompts and routing.

## Show run state on GitHub

A delivery from a GitHub integration that starts or joins runs shows their state on the item it came from. Every trigger on the integration does this with no setup.

- **Pull requests:** each agent that a pull request event starts gets one commit status on the head commit, named `keelgate / <agent>`. Its link opens the run. The status is `pending` while the run is queued, works or waits for a reply. When the run ends, it is `success`, `failure` for a failed run, or `error` for a run that ran out of budget, was paused by the loop guard or was stopped. A review that joins a running agent adds no second status. A push that joins it sets the status on the new commit. A new push marks the pending statuses of the older commits `success` with the description "Superseded by a newer commit."
- **Issues and comments:** one reaction shows all the runs. The first rule that matches sets it: `eyes` while any run is queued or works, `confused` when a run failed or needs attention, including a run that waits for a reply after a failed turn, `eyes` while any run waits for a reply, and `rocket` when every run succeeded or was cancelled.

To stop a run, open it from the status link and stop it on the run page.

The GitHub App needs the `statuses: write` (Commit statuses), `issues: write` and `pull_requests: write` permissions, and a `github.permissions` ceiling must include them. A failed write records a `triggers.feedback.write.v1` event and changes no run. Set `feedback.enabled: false` to write nothing back.

## Show run state on Slack

A mention or a direct message that starts or joins runs shows their state on that message. A reply in a thread shows the state of its own runs on the reply.

- **Reaction:** the GitHub reaction rules apply, shown as `eyes` for working, `x` for failed, `hourglass_flowing_sand` for waiting and `white_check_mark` for succeeded. A reply that resumes a waiting run sets `eyes` again.
- **Run link:** when a run the message started begins to work, the sender gets an ephemeral message in the thread with a link to the run. A message that joins a run gets no link.

Slack feedback needs the bot scopes `reactions:write` and `chat:write`, and the bot in the channel. An integration without `slack.botTokenRef` writes nothing back. Failed writes and `feedback.enabled` work as they do on GitHub.

## Give agents access

The integration's connection and MCP server have the integration's name. An `Agent` file grants them under `spec`, as it grants any other connection or MCP server:

```yaml
connectors:
  - connection: github-example-org
    actions: [read, write]
mcpTools:
  - server: github-example-org
    tools: [create_issue]
```

An `Environment` takes the same `connectors`. It has no `mcpTools`.

An integration grants nothing by existing. An agent reaches GitHub only with a scope on the connection, and calls a tool only with a scope on the MCP server. See [Policy and roles](policy-and-roles.md).

## Link accounts

A person links their GitHub, Slack, Plane, GitLab or Atlassian account on their profile in the console by signing in to that system. keelgate reads the account and then discards the token of that sign-in. A Slack sign-in must be to the integration's workspace, a Plane account must be a member of the integration's workspace, a GitLab account must be an active member of the integration's group and not a bot, an Atlassian account must be an active person with product access on the integration's site, and keelgate refuses an account that another person has already linked.

- Each person holds one account in each integration. Linking a second account replaces the first.
- **Unlink** on the profile removes the person's link.
- With `emailMatching`, a Slack sender with no link is matched to the keelgate user whose identity provider email equals the sender's confirmed Slack email. The bot token needs the `users:read` and `users:read.email` scopes. keelgate stores the match at the sender's first event, and the profile then shows the account as linked by email. A link replaces the match. Turning `emailMatching` off stops keelgate from using stored matches.
- The page of an integration with `accountLinking` lists every member of the tenant and whether they have linked an account. The list needs `identity:users:read`.
- Removing the `Integration` removes its links. An integration declared again under the same name starts with no links.

A delivery from a linked or matched account records the person, and so does the run it starts. Events sent before a person links stay unmatched. The run keeps the trigger as its creator and the integration's access, and the link grants the person nothing. See [Runs and sessions](../concepts/runs-and-sessions.md#who-started-a-run) for where the person appears.

## Check status

`keelgate apply` prints a line for an integration it refused, with the reason:

```
Refused Integration example/github-example-org: Signing secret: Secret github-example-org has no key webhook-secret.
```

| The message says | Do this |
| --- | --- |
| A Secret does not exist, or has no key | Add the value. For a file, check its path under `KEELGATE_DECLARED_SECRETS_DIR`. |
| A Secret has no label | Add the label `keelgate.evoelsewhere.asia/trigger-source: "true"` to the `Secret` document. |
| A `TriggerSource`, `Connection` or `MCPServer` exists and does not belong to this integration | Rename or remove that resource. The integration needs its own name for its parts. |
| The connection conflicts with another connection | Two connections serve the same host. Give each GitHub integration its own `owner`. |

The parts of an integration are reported on their own lines, as `Connection`, `MCPServer` and `TriggerSource`.

The console's **Integrations** page has three tabs. **Integrations** lists each integration with the triggers and agents that use it and any fault with its cause. **Connections** (`/integrations?tab=connections`) and **MCP servers** (`/integrations?tab=mcp-servers`) list the tenant's connections and MCP servers, including those an integration provides. Reading the integrations needs `platform:integrations:read`. `GET /api/v1/integrations` and the `integrations.list` and `integrations.get` tools in the keelgate MCP server return the same list.

Removing an `Integration` and applying deletes its parts and its account links. Its triggers stay and stop firing.

## Reference

See [Integrations: Contract and Projection](../adr/2026-12-01-integrations-contract-and-projection.md) for how an integration becomes a trigger source, a connection and an MCP server, and [Integration Account Links and Run Attribution](../adr/2026-12-01-integration-account-links-and-run-attribution.md) for account links.
