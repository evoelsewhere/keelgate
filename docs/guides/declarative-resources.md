# Declarative resources

A platform team keeps its tenants, models, agents, environments, integrations, triggers, roles and connections in files. `keelgate apply` reads the files and makes the platform match them. The files can live in a Git repository and go through review like any other change.

An item that comes from a file works like one built in the console. The console marks it as managed in Git and shows no edit controls for it.

The following guide assumes keelgate is installed. See [Deploying keelgate](deployment.md) for the install.

## Where the files live

`keelgate apply` reads one directory. Set it with `KEELGATE_DECLARED_DIR` in `.env`. The default is the `tenants` folder next to `compose.yaml`. Compose mounts it read-only at `/etc/keelgate/declared`.

```
declared/
├── platform/
│   ├── providers.yaml       # InferenceProvider
│   ├── models.yaml          # VirtualModel
│   └── roles.yaml           # PolicyRole that holds platform: scopes
└── example/
    ├── tenant.yaml          # KeelgateTenant
    ├── environments.yaml
    ├── agents.yaml
    ├── integrations.yaml
    ├── triggers.yaml
    └── roles.yaml
```

- Every `.yaml`, `.yml` and `.json` file is read, in every subfolder. Files and folders whose name starts with a dot are skipped.
- Folder and file names have no meaning. Arrange them as you like.
- One file can hold several resources, separated by `---`.
- The files must be readable by user `65532`, which the command runs as.

> [!IMPORTANT]
> One run reads one directory, and deletes every declared item the directory does not hold. Keep all tenants and all platform resources under one directory. Applying a part of it, or an empty directory, deletes the rest.

## Anatomy of a resource

```yaml
apiVersion: keelgate.evoelsewhere.asia/v1alpha1
kind: Environment
metadata:
  name: go-build
  annotations:
    keelgate.evoelsewhere.asia/repository: github.com/example-org/example-agents
spec:
  displayName: Go build
```

- **`apiVersion`:** always `keelgate.evoelsewhere.asia/v1alpha1`. A [`Secret`](#give-a-resource-a-secret) uses `v1`.
- **`kind`:** one of the kinds in this guide.
- **`metadata.name`:** the item's name. It is unique within its kind and tenant.
- **`metadata.annotations`:** the `repository` annotation is optional. The console shows "Managed by" and its value on the item. It grants nothing.
- **`spec`:** the settings of the kind. An unknown field is an error.

### Say which tenant owns it

`metadata.namespace` says who owns a resource. It has two forms:

| Value | Owner |
| --- | --- |
| `keelgate-tenant-<tenant>` | One tenant, such as `keelgate-tenant-example` |
| `keelgate-system` | The platform, for every tenant |

You can often leave it out:

| Kind | Without `metadata.namespace` |
| --- | --- |
| `VirtualModel`, `InferenceProvider` | Belongs to the platform. No other value is accepted. |
| `KeelgateTenant` | Takes none. It is the tenant. |
| `PolicyRole` with `spec.tenant` | Belongs to the platform |
| Every other kind | Belongs to the tenant, when the directory declares exactly one. With several tenants the field is required. |

The examples in these guides leave it out and assume a directory with one tenant.

## Apply the files

Run the commands from the folder that holds `compose.yaml`. Check the files first. This step contacts no service:

```powershell
docker compose run --rm --no-deps config validate /etc/keelgate/declared
```

```
15 resources in /etc/keelgate/declared are valid
```

Then apply them:

```powershell
docker compose run --rm config apply /etc/keelgate/declared
```

```
12 applied, 0 pending, 0 refused, 0 errors; 0 pruned
```

Resources can be in any order. The command applies each one after the ones it references. When a file does not load, nothing is applied and nothing is deleted.

### Read the result

A line is printed for each resource that was not applied, then the totals:

```
Pending Agent example/code-reviewer: Environment "go-build" not found or not ready.
Refused VirtualModel _platform/claude-sonnet: anthropic/sonnet is held by another virtual model
10 applied, 1 pending, 1 refused, 0 errors; 0 pruned
```

| Status | Means |
| --- | --- |
| applied | The item is live with this spec. |
| pending | A resource it references is missing or not ready, the item is not live yet, or its Secret is missing and the last applied version stays in service. The command tries three more times, two seconds apart. |
| refused | The spec is not valid, a Secret of a new or changed resource is missing, or an item built in the console holds the name. |
| error | A service could not be reached or failed. |
| pruned | The item was deleted, because no file declares it. |
| deletes deferred | A service refused a delete for now, such as an environment that an agent still uses. Run the command again. |

The exit code is `0` when everything applied, `1` when something did not or the files did not load, and `2` for a wrong command line. A resource that a tenant's service refuses also records a `declarative.resource.failed.v1` [event](../reference/events.md).

### Keep applying

Add `--watch` to apply again when a file changes, and every five minutes:

```powershell
docker compose run -d --name keelgate-config-watch config apply --watch /etc/keelgate/declared
docker logs -f keelgate-config-watch
```

### Options

Options go before the directory.

| Option | Default | Does |
| --- | --- | --- |
| `--watch` | off | Applies again on a change and on a timer |
| `--prune` | `true` | `--prune=false` deletes nothing |
| `--secrets <dir>` | the mounted secrets folder | Reads secret values from files. See [Give a resource a secret](#give-a-resource-a-secret). |
| `--retries`, `--retry-delay` | `3`, `2s` | How often a pending resource is tried again |
| `--keelgate-mcp <url>` | `http://mcp:8095/mcp` | keelgate's own MCP server, offered in every tenant. An empty value registers none. See [The keelgate MCP server](register-mcp-server.md#the-keelgate-mcp-server). |
| `--platform-mcp <provider>=<url>` | `slack=http://slack-mcp:8100/mcp` | The MCP server keelgate runs for an integration provider. See [Give agents Slack tools](integrations.md#give-agents-slack-tools). |

`docker compose run --rm config apply -h` lists them all. The defaults above are the ones the bundle sets in `compose.yaml`.

## Give a resource a secret

A resource never holds a secret value. It names a Secret and a key in it:

```yaml
signingSecretRef: { name: alertmanager-webhook, key: secret }
```

A Secret has a name, an owner and one or more keys. There are two ways to supply it.

### From files

Keep the values outside the directory with the resources. Write one file for each key:

```
/etc/keelgate/secrets/
└── keelgate-tenant-example/        # the owner, as in metadata.namespace
    └── alertmanager-webhook/       # the Secret's name
        └── secret                  # the key; the file's content is the value
```

Name the folder in `.env`:

```bash
KEELGATE_DECLARED_SECRETS_DIR=/etc/keelgate/secrets
```

The default is the `declared-secrets` folder next to `compose.yaml`, which Git ignores. Every `keelgate apply` reads it.

- `<name>/<key>` without the owner folder also works, and serves every owner.
- The files must be readable by user `65532`.
- A key whose name starts with a dot is not read, except `.dockerconfigjson`.

### From a Secret document

A `Secret` document in the declared directory works too. Use it for local values and tests, or when your deploy tool writes the file at deploy time. Do not commit real values.

```yaml
apiVersion: v1
kind: Secret
metadata:
  name: alertmanager-webhook
  labels:
    keelgate.evoelsewhere.asia/trigger-source: "true"
stringData:
  secret: local-only-value
```

- `stringData` takes plain text and `data` takes base64.
- The label `keelgate.evoelsewhere.asia/trigger-source: "true"` is required when a `TriggerSource`, `Integration`, `MCPServer` or `SkillMarketplace` reads the Secret. It is the owner's permission to use it.
- A document wins over a file with the same name and owner.

### Change a value

Change the file or the document, then run `keelgate apply` again. The services pick up the new value without a restart.

### When a Secret is missing

A run that does not find a Secret says so and exits with `1`. What happens to the resource depends on whether it worked before:

- **It is already in service and its declaration has not changed:** it stays in service with the credential of the last apply, and its line is `Pending`. A secrets directory that was not mounted therefore takes nothing down.
- **It is new, or its declaration changed:** it is refused and is not served.

A tenant's OIDC client secret follows the same rule while the tenant's `issuerURL` and `clientID` are unchanged. With another of either, the old secret is not kept, so it never reaches a new provider. One line break at the end of the secret's file is not part of the secret.

To withdraw a credential, delete the resource that uses it, or take the label off its Secret. Removing only the Secret does not withdraw it.

## Declare a tenant

A `KeelgateTenant` registers a tenant and its sign-in. Every other tenant resource needs one in the same directory. See [Tenants](tenants.md).

```yaml
apiVersion: keelgate.evoelsewhere.asia/v1alpha1
kind: KeelgateTenant
metadata:
  name: example
spec:
  displayName: Example Organisation
  oidc:
    issuerURL: https://idp.example.com/oauth2/default
    clientID: keelgate-production
    scopes: [openid, profile, email, groups]
    emailDomains: [example.com]
```

## Offer a model

A `VirtualModel` is a model every tenant can use, served as `<family>/<name>`.

```yaml
apiVersion: keelgate.evoelsewhere.asia/v1alpha1
kind: VirtualModel
metadata:
  name: claude-sonnet
spec:
  family: anthropic
  name: sonnet
  displayName: Claude Sonnet
  strategy: priority
  routes:
    - provider: bedrock:prod
      modelID: us.anthropic.claude-sonnet-5-5
      priority: 1
```

Each route names a provider as `<type>:<InferenceProvider name>`. A provider model can be the route of one virtual model only. See [Register an inference provider](register-inference-provider.md#offer-a-model-to-agents) for providers and routes.

## Create an environment

An `Environment` gives agents a sandbox image, a size, software, egress hosts and connectors.

```yaml
apiVersion: keelgate.evoelsewhere.asia/v1alpha1
kind: Environment
metadata:
  name: go-build
spec:
  displayName: Go build
  sandboxImage: keelgate-go
  size: { cpu: "2", memory: 4Gi, disk: 10Gi }
  software:
    - { name: postgresql, version: "18", memory: 1Gi }
    - { name: redis }
  variables:
    - { name: LOG_LEVEL, value: debug }
  setupScript: |
    git clone https://github.com/example-org/api && cd api && go mod download
  egressHosts: [proxy.golang.org]
  connectors:
    - connection: github-example-org
      actions: [read]
```

- `sandboxImage`: `keelgate-base`, `keelgate-go`, `keelgate-python` or `keelgate-node`, which every tenant has, or a `SandboxImage` the tenant declares. Without it the environment runs `keelgate-base`.
- `software`: tools and services from the catalogue, which `GET /api/v1/environment-software` lists. Without a `version` the default one is saved. `memory` raises the limit of a service, and the memory of the services counts towards the largest size with `size.memory`. An unknown or turned-off entry, one entry twice and two services on one port are refused.
- `variables`: plain settings of the sandbox. A variable is not a secret: a value that looks like a key is refused, and so is a name that the platform or the software sets.
- `setupScript`: a shell script, at most 64 KiB, that prepares the home folder before the agent's first command.
- `connection`: a `Connection` of the tenant, or the connection an `Integration` of that name provides.

See [Create an environment](create-an-environment.md) for images and sizes.

## Create an agent

An `Agent` is an agent whose slug is its `metadata.name`.

```yaml
apiVersion: keelgate.evoelsewhere.asia/v1alpha1
kind: Agent
metadata:
  name: code-reviewer
spec:
  displayName: Code reviewer
  description: Reviews pull requests for correctness.
  identityMode: autonomous
  model: { family: anthropic, name: sonnet }
  systemPrompt: |
    Review pull requests for correctness.
  environments:
    - name: go-build
      default: true
  connectors:
    - connection: github-example-org
      actions: [read, write]
  mcpTools:
    - server: github-example-org
      tools: [create_review]
  budget: { limitUSD: 50, resetCadence: monthly }
```

- `model`: the family and name of a declared `VirtualModel`. `reasoningEffort` inside it is optional: `low`, `medium`, `high`, `xhigh` or `max`, and unset is the model's default. See [Reasoning effort](create-an-agent.md#reasoning-effort). `runChoice` is optional too: `allowed`, the default, lets people choose another model and effort for one run, and `fixed` does not. See [Model for a run](create-an-agent.md#model-for-a-run).
- `environments`: the `Environment` resources the agent can use. Mark one as the default.
- `bundles`: up to 50 `SkillBundle` names. The agent keeps a name whose bundle does not exist, and reads leave it out until the bundle exists.
- `mcpTools`: the tools the agent can call on each `MCPServer` of the tenant or the platform, including the MCP server an [`Integration`](integrations.md) provides under its own name.
- `identityMode`: fixed once the agent exists. To change it, remove the `Agent`, apply, then add it again.
- `framework`: `claude-code` (default), `codex` or `opencode`.
- `connectivity`: `mode` is `none` (default), `whitelist` or `open`. `hosts` lists the hosts allowed in `whitelist` mode.
- `scopes`: extra scopes on the agent's grant.
- `maxConcurrentRuns`: the agent's concurrent run limit, or the install default when unset.
- `idleTimeoutSecs`: how long a run of the agent stays idle before its session closes, 1 to 86400 seconds. See [Idle timeout](create-an-agent.md#idle-timeout).
- `guardrails`: the loop guard's `repeatedCallWarn`, `repeatedCallPause`, `waitRearmWarn` and `waitRearmPause`. Each pause must be above its warn.
- `budget`: `limitUSD`, `perRunLimitUSD` and `resetCadence` (`weekly` or `monthly`, `monthly` by default).

`metadata.name` starts with a letter, uses lowercase letters, digits and hyphens, and has at most 52 characters. `delegated`, `autonomous` and `session-manager-pool` are reserved.

The agent's grant comes from its spec. See [Create an agent](create-an-agent.md) for what each setting does.

## Connect a trigger source

A `TriggerSource` is the webhook endpoint that Alertmanager or any other system posts events to. GitHub, Slack, Plane, GitLab and Atlassian sources come from an [`Integration`](integrations.md), and a `TriggerSource` for one of them is refused.

```yaml
apiVersion: keelgate.evoelsewhere.asia/v1alpha1
kind: TriggerSource
metadata:
  name: alerts
spec:
  provider: alertmanager
  signingSecretRef: { name: alertmanager-webhook, key: secret }
```

`signingSecretRef` names a [Secret](#give-a-resource-a-secret).

The endpoint is `https://api.<host>/api/v1/webhooks/<source id>`. The trigger wizard and a trigger's detail view in the console show it. `GET /api/v1/trigger-sources` lists each source's `id`. Removing a `TriggerSource` and adding it again, or changing its `provider`, gives it a new endpoint.

For a system with no built-in provider, use `provider: generic`:

```yaml
apiVersion: keelgate.evoelsewhere.asia/v1alpha1
kind: TriggerSource
metadata:
  name: tracker
spec:
  provider: generic
  config:
    verification:
      { method: hmac_sha256, header: X-Signature, encoding: hex }
    event_type: { path: event }
    attribution:
      links:
        - label: "#{{ data.number }} {{ data.title }}"
          url: "https://tracker.example.com/projects/{{ data.project_id }}/issues/{{ data.id }}"
      actor: { name: Tracker, kind: system }
      object:
        label: "#{{ data.number }} {{ data.title }}"
        url: "https://tracker.example.com/projects/{{ data.project_id }}/issues/{{ data.id }}"
      verbs:
        issue.created: created
        issue.comment.created: commented on
  signingSecretRef: { name: tracker-webhook, key: secret }
```

`verification.method` is `hmac_sha256`, `standard_webhooks` or `bearer`. `header`, `prefix` and `encoding` apply to `hmac_sha256` only, and `event_type` takes a `header` or a `path`.

The optional `attribution` block sets the links and the event summary a run shows. [Create a trigger](create-a-trigger.md#connect-any-other-system) describes its `links`, `actor`, `object` and `verbs` keys.

## Create a trigger

A `Trigger` starts runs of an agent on a webhook event, a schedule, a manual fire or a platform event.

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

A webhook trigger sets exactly one of `integration` and `source`. `integration` names an `Integration` of the tenant, for GitHub, Slack, Plane, GitLab and Atlassian events. `source` names a `TriggerSource`, such as `source: alerts` with `eventType: alert.firing`.

Set `kind: scheduled` with a `schedule`, `kind: manual` with `manual.inputs`, or `kind: event` with an `eventType` such as `agents.run.failed.v1`, for the other kinds. An event trigger also takes `match`, `matchContains` and `ignoreOwnRuns`. A trigger names one `agent` or a `routing` block of candidate agents. Every agent it starts must be a declared, autonomous `Agent`. See [Create a trigger](create-a-trigger.md) for filters, prompts and routing.

## Grade an agent's runs

A `Grader` asks fixed questions about each run of one agent when the run ends. A decision model answers them from the run's recorded events.

```yaml
apiVersion: keelgate.evoelsewhere.asia/v1alpha1
kind: Grader
metadata:
  name: code-reviewer-review
spec:
  agent: code-reviewer
  description: Checks that a review reports correctness problems.
  model: { family: typesafe, name: jev-1-14 }
  minPassRate: 90%
  questions:
    - name: posted-review
      type: boolean
      question: Did the agent post a review through its own tool calls?
      expect: true
```

[Create a Grader](create-a-grader.md) describes the fields, the question types and where to read the grades.

## Bundle skills

A `SkillBundle` groups skills and plugins of the tenant. `metadata.name` is the bundle's slug.

```yaml
apiVersion: keelgate.evoelsewhere.asia/v1alpha1
kind: SkillBundle
metadata:
  name: code-review
spec:
  name: Code review
  description: Skills for reviewing pull requests.
  skills:
    - { marketplace: team-skills, path: skills/review-checklist }
    - { marketplace: team-skills, path: skills/pdf }
  plugins:
    - { source: official, name: code-review }
```

- `name`: the bundle's display name, up to 100 characters.
- `description`: optional, up to 500 characters.
- `skills`: up to 50 skills in order, each a `SkillMarketplace` name of the tenant and the skill's folder in its repository. A skill can be listed once.
- `plugins`: optional, up to 20 plugins, each the slug of a source that was imported in the console and the plugin's name. `skills` may be left out when there is one. See [use plugins](use-plugins.md).

A bundle stays pending until each marketplace and each source it names exists. A skill the marketplace does not serve is kept and left out of the bundle until the marketplace serves it. See [Register a skill marketplace](register-skill-marketplace.md#bundle-skills) for the bundle API.

## Grant access with a role

A `PolicyRole` grants scopes to every user in the tenant whose identity provider role claim matches `role`. Without `role`, the name is `metadata.name`.

```yaml
apiVersion: keelgate.evoelsewhere.asia/v1alpha1
kind: PolicyRole
metadata:
  name: reviewers
spec:
  role: Reviewers
  scopes:
    - agents:runs:code-reviewer:read
    - agents:runs:code-reviewer:write
  budget: { limitUSD: 200, resetCadence: monthly }
```

`budget` gives each holder the limit, or one shared limit with `pooled: true`.

A tenant's own role cannot hold `platform:` scopes. Declare such a role as a platform resource and name the tenant in `spec.tenant`. The directory must declare that tenant, or the files do not load:

```yaml
apiVersion: keelgate.evoelsewhere.asia/v1alpha1
kind: PolicyRole
metadata:
  name: example-role-admins
spec:
  tenant: example
  role: Role Admins
  scopes: [platform:roles:read, platform:roles:write]
```

See [Policy and roles](policy-and-roles.md) for scopes.

## Other kinds

| Kind | Guide |
| --- | --- |
| `InferenceProvider` | [Register an inference provider](register-inference-provider.md) |
| `Integration` | [Connect GitHub, Slack, Plane, GitLab and Atlassian](integrations.md) |
| `Connection` | [Register a connection](register-connection.md) |
| `MCPServer` | [Register an MCP server](register-mcp-server.md) |
| `SkillMarketplace` | [Register a skill marketplace](register-skill-marketplace.md) |
| `OAuthClient` | [OAuth clients](oauth-clients.md) |
| `SandboxImage` | [Create an environment](create-an-environment.md#register-a-sandbox-image) |

## Lock a tenant

Set `apiAuthoring: Disabled` on the `KeelgateTenant` to make the files the only way to change the tenant's agents, environments, trigger sources, triggers and roles:

```yaml
apiVersion: keelgate.evoelsewhere.asia/v1alpha1
kind: KeelgateTenant
metadata:
  name: example
spec:
  displayName: Example Organisation
  oidc:
    issuerURL: https://idp.example.com/oauth2/default
    clientID: keelgate-production
    emailDomains: [example.com]
  apiAuthoring: Disabled
  budget: { limitUSD: 1000, resetCadence: monthly }
```

With `Disabled`:

- The console, API and MCP server refuse those writes with HTTP 403 and the code `api_authoring_disabled`.
- Items built in the console become read-only.
- Runs, manual fires, grants and PATs stay available.

`budget` sets the tenant's spending limit.

Virtual models have one switch for the platform. Set `catalog.apiAuthoring` to `false` in `config/cmd.inference-gateway.yaml` of the bundle, then run `docker compose up -d --force-recreate`.

## Change and delete items

| What | Happens |
| --- | --- |
| Edit a resource | The item changes to match. |
| Remove a resource | The item is deleted. A deleted agent keeps its runs, sessions and events. |
| Remove a `TriggerSource` or an `Integration` | Its triggers stay and stop firing until it is declared again. |
| Remove a `Grader` | Its grades stay. Views no longer show them. |
| Declare a name that a console item holds | The resource is refused, and the console item stays. |
| Edit or delete a declared item in the console or API | The API refuses with HTTP 409 and the code `managed_by_resource`. |

Connections, MCP servers and OAuth clients added through the API share `connections.json`, `servers.json` and `oauth-clients.json` with the declared ones. `keelgate apply` copies them unchanged and refuses a declared connection or MCP server with the name of one. A declared `OAuthClient` with the `clientId` of one wins over it.

A declared resource references declared resources only. An item built in the console counts as missing, even when its name matches. Items built in the console or through the API are never deleted by `keelgate apply`.

The [integrations added in the console](integrations.md#connect-github-in-the-console) share the registry files with the declared ones. `keelgate apply` copies them unchanged and refuses a declared resource with one of their names. It stops without applying when `connections.json`, `servers.json` or `integrations.json` of the `registry` volume cannot be read, because writing over such a file would drop them. Delete the file and apply again: `config-sync` restores its entries within five minutes.

## Who can apply

Anyone who can change the declared directory, or run the `config` service, can give any agent and any role every scope. Protect the repository's main branch and the host accordingly.

## Reference

See the [declarative resources ADR](../adr/2026-10-24-declarative-resources.md) and the [Docker runtime ADR](../adr/2026-12-15-docker-runtime.md) for the design. Working examples of each kind are in `deploy/local/declarative/`.
