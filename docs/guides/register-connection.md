# Register a connection

For agents to be effective, they often need to reach external services. keelgate grants this access through a `Connection`, which brokers the agent's request. The egress gateway intercepts the agent's outbound call and injects the credential in flight, provisioning for the upstream service just-in-time. The agent never holds the secret and cannot exfiltrate it.

A connection belongs to one tenant.

The following guide assumes keelgate is already installed. See [Deploying keelgate](deployment.md) for the install.

## Configure a connection

Declare a `Connection` in the [declared directory](declarative-resources.md#where-the-files-live). Agents of the tenant can then be granted access to it.

```yaml
apiVersion: keelgate.evoelsewhere.asia/v1alpha1
kind: Connection
metadata:
  name: prod-cluster
spec:
  adapter: kubernetes
  baseHost: k8s.example.com
  secretRef: prod-cluster-token
  secretKey: token
  caCert: |
    -----BEGIN CERTIFICATE-----
    ...
    -----END CERTIFICATE-----
```

- `adapter`: selects the credential mechanism. See [Adapters](#adapters) for the available adapters and their config.
- `baseHost`: the upstream host the gateway terminates and re-originates, such as `k8s.example.com`. Add the port when it is not 443, such as `k8s.example.com:6443`.
- `secretRef`: the name of the tenant's Secret that holds the credential. `secretKey` names the key in it, and can be left out when the Secret has one key.
- `config`: adapter-specific settings that are passed to the adapter as written. Key names follow each adapter's own convention, for example `placeholderEnv` for `apikey`. Each adapter's keys are listed under [Adapters](#adapters).

## Store the credential

Put the credential in a file. For the connection above:

```
/etc/keelgate/secrets/keelgate-tenant-example/prod-cluster-token/token
```

[Give a resource a secret](declarative-resources.md#give-a-resource-a-secret) describes the layout and the other way to supply it.

## Apply it

```powershell
docker compose run --rm config apply /etc/keelgate/declared
```

A connection that is not accepted gets a line with the reason:

```
Refused Connection example/prod-cluster: Secret "prod-cluster-token" has no usable key "token"
```

The console lists the tenant's connections on the **Connections** tab of the **Integrations** page (`/integrations?tab=connections`).

## Add a connection in the console

A `platform-admin` can add an `apikey` or `kubernetes` connection on the **Connections** tab, with no file and no restart.

1. Choose **Add connection**, then **API key** or **Kubernetes**.
2. Enter the name, the host and the credential. An `apikey` connection can also name its headers and, under **More settings**, the sandbox variable, the Git user and a certificate authority.
3. Save. The row says **Still connecting** until the connection is in service, usually a few seconds.

Open a connection to **Edit** it, **Replace credential** or **Delete** it. The stored credential is never shown. A new host needs the credential again. A connection that an agent uses cannot be deleted, and the dialog names those agents. A connection of a file says **Managed in files** and cannot be changed here. A part of an integration is changed on the integration.

## Add a connection through the API

A `platform-admin` can add an `apikey` or `kubernetes` connection without a file, with `POST /api/v1/connections`:

```json
{"name": "acme", "adapter": "apikey", "base_host": "api.acme.example", "credential": "...",
 "config": {"headers": [{"name": "X-Api-Key"}], "placeholder_env": "ACME_API_KEY"}}
```

`PATCH /api/v1/connections/{name}` changes it and `DELETE` removes it. A change carries the `version` of the item. The credential is never returned, and it must be sent again when `base_host` changes. keelgate seals it with `KEELGATE_SECRETS_ENCRYPTION_KEY`, and `config-sync` puts the connection into service within seconds. A connection that a live agent uses cannot be deleted. A connection of a file is read-only here. The routes need `platform:connections:read` and `platform:connections:write`, and a tenant whose `apiAuthoring` is `Disabled` refuses the writes. A connection on a private address also needs `KEELGATE_ENDPOINTS_ALLOW_PRIVATE=true`.

To change a credential, change the file and run the command again. The gateway uses the new value for the next request. A connection whose Secret is missing in a run [keeps the credential of the last apply](declarative-resources.md#when-a-secret-is-missing). To withdraw a credential, delete the connection.

## Adapters

The `adapter` selects how the gateway obtains the upstream credential. keelgate provides a default `passthrough` for all whitelisted egress that does not require token injection. The available adapters:

### github_app

Authenticates an agent to GitHub as a GitHub App installation. A `github_app` connection comes from a GitHub `Integration`, which holds the App's ID, installation, owner and permission ceiling. See [Connect GitHub, Slack, Plane, GitLab and Atlassian](integrations.md). A `Connection` with this adapter that you declare yourself is refused.

The connection has the integration's name. It does not name repositories. An agent is narrowed to specific repositories when a connector is attached to it, which compiles to a qualified grant; the App installation bounds everything beyond that.

A tenant can hold one GitHub integration, and so one `github_app` connection, per GitHub organization, each with its own `owner`. A request whose path names an owner, such as a clone or `/repos/{owner}/...`, uses the connection with that `owner`. A GraphQL request uses the connection of the owners its document names, or of the objects its node ids identify. A search request uses the connection of its `repo:`, `org:` or `user:` qualifiers. A request tied to no owner, such as a `viewer` query, uses the one connection the agent is granted. An agent granted several of them is denied that request with the reason `connection_unresolved`, and the denial states which part could not be tied to an owner. `keelgate apply` refuses a second `github_app` connection on the same host that repeats an `owner`, and a connection of another adapter on a host that another connection already serves.

### kubernetes

Authenticates an agent to the API server of a Kubernetes cluster you own, as a ServiceAccount. `secretRef` should hold the bearer token under `secretKey: token`. The adapter reads no `config`.

Set `caCert` to the cluster's CA certificate in PEM. It is a connection field rather than adapter config, because the gateway makes the outbound TLS connection and no adapter dials the upstream.

Extract it from your kubeconfig:

```bash
kubectl config view --raw --minify \
  -o jsonpath='{.clusters[0].cluster.certificate-authority-data}' | base64 -d
```

`baseHost` must be a DNS hostname, not a bare IP. TLS to an IP literal carries no SNI, and the sandbox's egress interception cannot authorize it.

### apikey

Injects a static secret, such as a personal access token or an API key, into the request headers of one host. Use it for a host that none of the other adapters fits, for example the GitHub Packages npm registry.

```yaml
apiVersion: keelgate.evoelsewhere.asia/v1alpha1
kind: Connection
metadata:
  name: github-packages
spec:
  adapter: apikey
  baseHost: npm.pkg.github.com
  secretRef: github-packages-token
  config:
    headers:
      - name: Authorization
        prefix: "Bearer "
    placeholderEnv: NPM_TOKEN
```

- `baseHost`: the one host the connection serves. It must be a DNS hostname, not a bare IP, for the same reason as `kubernetes`.
- `secretRef`: the tenant's Secret that holds the token. `secretKey` selects a key when the Secret has more than one.
- `config.headers`: 1 to 8 headers to inject. Each has a `name` (letters, digits and hyphens, at most 64 characters, not a reserved header, no case-insensitive duplicates) and an optional `prefix` (at most 256 characters). The injected value is the prefix followed by the secret. When `headers` is omitted the gateway sends `Authorization: Bearer <secret>`. Every header uses the same secret.
- `config.placeholderEnv`: optional name of an environment variable the sandbox sets to a placeholder, so a client such as npm (`_authToken=${NPM_TOKEN}`) sends the header at all. The gateway replaces the placeholder with the real secret. The name is an identifier of at most 128 characters and cannot be a loader or process variable such as `PATH` or `LD_PRELOAD`, or start with `KEELGATE_`.
- `config.gitBasicUser`: optional user name for git over HTTPS. A git clone, fetch or push through the connection then sends the secret as the HTTP Basic password of this user, and every other request sends the configured headers. Use it for a git host that refuses a bearer token on git, such as GitLab. The name has at most 64 printable ASCII characters and no space or colon.

Other keys under `config` are rejected. The connection grants `connection:<name>:read` for `GET` and `HEAD` and `connection:<name>:write` for `POST`, `PUT`, `PATCH` and `DELETE`. On a connection with `gitBasicUser`, a git fetch or clone needs `read`, and a git push needs `write`. To rotate the token, change its file and run `keelgate apply` again.

### slack_bot

Holds the bot token of a Slack [integration](integrations.md) that sets `slack.botTokenRef`, for keelgate's own components. A `slack_bot` connection declared on its own is refused. It serves no host and has no actions, and an agent connector on it grants nothing: agents reach Slack through the Slack MCP server.

See [connectivity](../architecture/connectivity.md) and [egress gateway](../architecture/egress-gateway.md) for how credentials are brokered.
