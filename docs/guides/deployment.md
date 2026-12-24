# Deploy keelgate

keelgate runs on one machine with a container engine and Compose. This guide takes you from an empty host to a platform your team can sign in to, with a first model and a first agent run.

To try keelgate on a laptop first, clone the repository and run `make setup`, then `make up`. [Local development](../contributing/local-development.md) describes it.

## What runs on the host

- **The platform services**: identity, policy, agents, triggers, events, skills, the inference and tool gateways, and the console. They share one internal network with Postgres and Redis.
- **The enforcement proxy**: the only way out of a tenant network. It decides every request of an agent.
- **The ingress**: terminates TLS. The console answers on `<host>` and the API on `api.<host>`, or on the host `KEELGATE_API_HOST` names.
- **Agent and sandbox containers**: `keelgate-agents` starts and removes them through a socket proxy. Each tenant gets its own internal network with no route out.

[Runtime topology](../architecture/runtime-topology.md) shows how they connect.

## Before you begin

You need:

- **A host**: Linux, or Windows with WSL2, with 4 CPUs, 8 GiB of memory and 30 GB of free disk. On Windows, run every command of this guide inside the WSL2 distribution and keep the files on its Linux file system. See [Size the host](#size-the-host).
- **A kernel with Landlock** (Linux 5.19 or later, with `landlock` in `/sys/kernel/security/lsm`). keelgate confines each run's file access with it.
- **A container engine** with Compose 2.30 or later. One of:
  - Docker Engine 27 or later
  - Docker Desktop with the WSL2 backend
  - Podman 5 or later, rootless, with its Docker-compatible socket (`systemctl --user enable --now podman.socket`)
- **Two host names** that resolve to the host: one for the console, such as `keelgate.example.com`, and the same name with `api.` in front.
- **A TLS certificate** that covers both names.
- **An OIDC provider** for your people, such as Microsoft Entra, Okta or Google Workspace.
- **A model provider** and its credential, such as Anthropic, OpenAI, Amazon Bedrock or an endpoint of your own.

Open port 443 to your users, and port 80 if you want HTTP redirected to HTTPS. Nothing else needs to be reachable. The host needs outbound HTTPS to the image registry, your OIDC provider, your model provider and the systems your agents work with.

## Get the bundle

Download `keelgate-compose-<version>.tgz` from the [releases page](https://github.com/evoelsewhere/keelgate/releases) and unpack it:

```bash
tar -xzf keelgate-compose-<version>.tgz
cd keelgate-compose-<version>
cp .env.example .env
chmod 600 .env
```

It holds `compose.yaml`, the config templates and the ingress configuration, and it runs the images of its own release. `images.lock.env` lists the digest of each image, so you can check what you pulled.

To run images you build yourself, clone the repository instead, run `make images IMAGE_TAG=<tag>` (and `make software-images IMAGE_TAG=<tag>` for the tools environments can choose), work in `deploy/compose` and set `KEELGATE_TAG=<tag>` in `.env`.

## Create the secrets

Keep every secret in one directory that only you can enter. The containers run as another user, so the files inside are readable by others and the mode of the directory protects them:

```bash
sudo install -d -m 700 -o "$USER" /etc/keelgate
sh gen-component-credentials.sh /etc/keelgate
openssl genrsa -out /etc/keelgate/signing.key 4096
chmod 644 /etc/keelgate/signing.key
mkdir -p /etc/keelgate/tls /etc/keelgate/declared
```

`gen-component-credentials.sh` writes one credential for each platform service, the credential of `keelgate apply`, and the digests the identity service checks them against. It never replaces a credential that exists.

Copy your certificate chain to `/etc/keelgate/tls/fullchain.pem` and its key to `/etc/keelgate/tls/privkey.pem`.

Generate the values for `.env`, each one once:

```bash
openssl rand -hex 24      # DB_PASSWORD, and again for REDIS_PASSWORD
openssl rand -base64 32   # BFF_SESSION_SECRET, again for KEELGATE_TRIGGERS_ENCRYPTION_KEY and again for KEELGATE_SECRETS_ENCRYPTION_KEY
```

Then fill in `.env`:

```bash
KEELGATE_HOST=keelgate.example.com

DB_PASSWORD=<generated>
REDIS_PASSWORD=<generated>
BFF_SESSION_SECRET=<generated>
KEELGATE_TRIGGERS_ENCRYPTION_KEY=<generated>
KEELGATE_SECRETS_ENCRYPTION_KEY=<generated>

KEELGATE_SIGNING_KEY_FILE=/etc/keelgate/signing.key
KEELGATE_CONFIG_CREDENTIAL_FILE=/etc/keelgate/config.credential
KEELGATE_COMPONENT_CREDENTIALS_DIR=/etc/keelgate/components
KEELGATE_COMPONENT_VERIFIER_FILE=/etc/keelgate/component-credentials.json
KEELGATE_TLS_CERT=/etc/keelgate/tls/fullchain.pem
KEELGATE_TLS_KEY=/etc/keelgate/tls/privkey.pem

KEELGATE_DECLARED_DIR=/etc/keelgate/declared
# KEELGATE_HOST_MEMORY_BUDGET=6Gi
```

| Setting | Holds |
|---|---|
| `KEELGATE_HOST` | The console host name. The API is `api.<host>` unless `KEELGATE_API_HOST` is set. Tokens and cookies carry it, so keep it once people sign in. |
| `KEELGATE_API_HOST` | Optional. The API's host, such as `gateway.example.com`. See [Choose the API address](#choose-the-api-address). |
| `DB_PASSWORD`, `REDIS_PASSWORD` | Passwords of the bundled Postgres and Redis. Postgres stores `DB_PASSWORD` in its volume on first start. |
| `BFF_SESSION_SECRET` | Signs the console's session cookie. 32 characters or more. |
| `KEELGATE_TRIGGERS_ENCRYPTION_KEY` | Encrypts stored webhook secrets. Without it they cannot be read again. |
| `KEELGATE_SECRETS_ENCRYPTION_KEY` | Encrypts the credentials added in the console: provider API keys, the [registry passwords](create-an-environment.md#register-a-sandbox-image) of sandbox images and the credentials of [integrations](integrations.md#connect-github-in-the-console), connections and MCP servers. Without it they cannot be read again, and each has to be entered again. |
| `KEELGATE_ENDPOINTS_ALLOW_PRIVATE` | Optional. `true` lets an address typed into the console use private addresses: a model provider, image registry or MCP server, which may then also use `http`, a connection, and a [self-hosted GitLab or Plane](integrations.md#a-self-hosted-system-on-a-private-address). See [Register an inference provider](register-inference-provider.md#add-a-provider-in-the-console), [an MCP server](register-mcp-server.md#add-a-server-through-the-api) and [a connection](register-connection.md#add-a-connection-through-the-api). |
| `KEELGATE_SIGNING_KEY_FILE` | The RSA key that signs platform tokens. |
| `KEELGATE_CONFIG_CREDENTIAL_FILE` | The credential of `keelgate apply`. |
| `KEELGATE_COMPONENT_CREDENTIALS_DIR`, `KEELGATE_COMPONENT_VERIFIER_FILE` | The credentials of the platform services and their digests. |
| `KEELGATE_TLS_CERT`, `KEELGATE_TLS_KEY` | Your certificate chain and key. |
| `KEELGATE_DECLARED_DIR` | The directory `keelgate apply` reads. |
| `KEELGATE_DECLARED_SECRETS_DIR` | An optional directory of secret values, one file for each key, for people who keep them out of the declared files. See [Declarative resources](declarative-resources.md). |
| `KEELGATE_HOST_MEMORY_BUDGET` | Optional. The most memory agent and sandbox containers may hold together. See [Size the host](#size-the-host). |
| `KEELGATE_ENGINE_SOCKET` | The engine socket. The default is `/var/run/docker.sock`. For rootless Podman set the full path of `$XDG_RUNTIME_DIR/podman/podman.sock`. |
| `KEELGATE_HTTPS_PORT`, `KEELGATE_HTTP_PORT` | The published ports, 443 and 80 by default. A rootless engine cannot use ports below 1024 unless the host allows it. |

## Choose the API address

The API answers at `api.<host>`. To give it another name, set `KEELGATE_API_HOST` in `.env`:

```bash
KEELGATE_API_HOST=gateway.example.com
```

- It is a host with an optional port, without a scheme and without a path, and it is not `KEELGATE_HOST`. The start fails otherwise.
- The name must resolve to this machine, and the TLS certificate must cover it and `<host>`.
- Add the port when the ingress publishes one other than 443, such as `gateway.example.com:8443`. Leave `:443` out.
- The console's setup commands, webhook URLs, MCP server addresses, the GitHub App and the OAuth metadata use it. Wherever this documentation says `api.<host>`, use your name.
- The ingress still sends a host that begins with `api.` to the platform, but sign-in discovery for MCP clients trusts the configured name only.

Set it before people connect tools. After a change, run `docker compose up -d --wait`, then update every address that was copied out: tool settings, webhook URLs at the sender, and the webhook URL of a connected GitHub App.

## Start the platform

```bash
docker compose up -d --wait
```

Compose starts Postgres and Redis, renders the configuration, runs the one-shot `migrate` service, then starts the platform services and the ingress. `--wait` returns when every service is healthy. The first start pulls the images and takes a few minutes.

`keelgate-agents` checks the engine first. If it does not become healthy, `docker compose logs agents` names the missing capability. See [What the engine check covers](#what-the-engine-check-covers).

## Register a tenant and a model

Tenants, models, agents and roles are files. Register `https://<host>/auth/callback` as a redirect URI on your OIDC client, then write `/etc/keelgate/declared/platform.yaml`. Put the `Secret` in a file of its own, `/etc/keelgate/declared/secrets.yaml`, so you can keep it out of version control:

```yaml
apiVersion: keelgate.evoelsewhere.asia/v1alpha1
kind: KeelgateTenant
metadata:
  name: acme
spec:
  displayName: Acme
  active: true
  oidc:
    issuerURL: https://login.acme.example
    clientID: <application client id>
    scopes: [openid, profile, email, groups]
    emailDomains: [acme.example]
  # Who administers the organization. Without an admin, nobody can give anyone access.
  admins:
    emails: [you@acme.example]
---
apiVersion: keelgate.evoelsewhere.asia/v1alpha1
kind: InferenceProvider
metadata:
  name: anthropic
spec:
  type: compatible
  displayName: Anthropic
  compatible:
    baseURL: https://api.anthropic.com/v1
    apis: [messages]
    apiKeySecretRef: {name: anthropic, key: apiKey}
---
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
    - provider: compatible:anthropic
      modelID: <a model id your provider lists>
      priority: 1
```

```yaml
# secrets.yaml
apiVersion: v1
kind: Secret
metadata:
  name: anthropic
  namespace: keelgate-system
stringData:
  apiKey: <your API key>
```

`admins` names the people who get the `platform-admin` role when they sign in. Name at least yourself. Which list works depends on what your provider puts in the ID token:

| Your provider | Use |
| --- | --- |
| Sends `email_verified: true` | `admins.emails` |
| Sends groups. Dex and Okta need `groups` in `scopes`, and Okta also a groups claim on the application | `admins.groups` |
| Sends neither, or no `email_verified`, as Microsoft Entra ID does | `admins.subjects`, the `sub` of each person, or `admins.groups` with app roles or group IDs |

Ask only for scopes your provider knows: Microsoft Entra ID has no `groups` scope, and its groups claim is set on the app registration. See [Admins](tenants.md#admins).

Check the files, then apply them:

```bash
docker compose run --rm config validate /etc/keelgate/declared
docker compose run --rm config apply /etc/keelgate/declared
```

The last line of the output counts the result:

```
3 applied, 0 pending, 0 refused, 0 errors; 0 pruned
```

`apply` makes the platform match the directory. Run it again after every change. An item you delete from the directory is removed from the platform, so keep the directory in version control, without `secrets.yaml`.

- [Tenants](tenants.md): sign-in, email domains and shared domains.
- [Register an inference provider](register-inference-provider.md): the other provider types.
- [Declarative resources](declarative-resources.md): every kind you can declare.
- [Policy and roles](policy-and-roles.md): who can do what.

## Verify the installation

```bash
docker compose ps
curl -s -o /dev/null -w '%{http_code}\n' https://api.<host>/v1/models
docker network inspect keelgate-t-acme --format '{{.Internal}}'
```

Every service is healthy. The API answers `401` without a token, which proves the certificate and the route. The tenant's network prints `true`: it has no route out.

Then open `https://<host>`, sign in as one of the admins, [create an agent](create-an-agent.md) and start a run. A person without any role signs in and sees **No pages to open**. Before colleagues can run an agent, [give them a role with a model scope](tenants.md#give-people-access). `docker ps --filter label=keelgate.managed=true` lists the containers keelgate started for it.

## Size the host

The platform services, Postgres and Redis use about 400 MiB when idle. Plan 2 GiB for them under load.

The rest goes to the containers `keelgate-agents` starts:

| Container | Hard limit | How many |
|---|---|---|
| Agent | 1 GiB | Two idle ones for each tenant, plus one or more for each agent that has run in the last 30 minutes. Fewer when memory is short |
| Sandbox | 4 GiB, or the size of the agent's environment | One for each run that uses an environment, until the run ends or has been idle for 20 minutes |

`KEELGATE_HOST_MEMORY_BUDGET` caps the sum of these limits. Left out, or `auto`, it is the memory the container engine reports, on Docker Desktop that of the WSL2 virtual machine, less 2 GiB and at least half of it. keelgate reads it again every minute. A run whose agent does not fit waits as `pending`, and fails after 3 minutes when none of the agent's containers is running. When a run or a sandbox does not fit, keelgate first removes the spare containers that no agent uses. Then it removes the containers of agents that have no run, the agent that has been idle the longest first. An agent keeps its containers for 1 minute after its last run. It loses the files of its finished runs when its containers go, and its next run takes a few seconds longer to start. With `coldAfterSecs: 0` or `minReplicas` above 1, keelgate keeps the containers of idle agents. A sandbox gets an error when there is still no room. Below `5Gi` no sandbox of the default size ever fits, since the agent that asks for it holds 1 GiB. To run several agents with sandboxes at once on a small host, lower the memory of their [environments](create-an-environment.md) in the console.

The images take about 6 GB of disk. Plan more for the workspaces of your agents and for Postgres.

## What the engine check covers

`keelgate-agents` verifies these when it starts and refuses to run agents when one is missing:

| Check | Why it matters |
|---|---|
| Engine API version | The runtime uses calls that older engines lack. |
| cgroup v2 with the memory and pids controllers | Limits hold, and an idle agent gives its memory back in place. A rootless engine needs the controllers delegated to the user. |
| An internal network with a static address | A tenant network has no route out, and a container's address is its identity. |
| No external DNS on an internal network | An agent container cannot resolve a name outside the platform. |
| Landlock inside a container | Each run's file access is confined. |

## Operate the platform

**See what happens**

```bash
docker compose logs -f agents egress-gateway
```

[Monitor keelgate](monitor-keelgate.md) exports traces and metrics.

**Restart the host.** The services start again with the engine. `keelgate-agents` replaces the agent containers that stopped with the host.

**Back up.** Copy the database, and keep `/etc/keelgate` and `.env` in your secret store. A database without `KEELGATE_TRIGGERS_ENCRYPTION_KEY` has lost its webhook secrets, and one without `KEELGATE_SECRETS_ENCRYPTION_KEY` has lost the credentials added in the console.

```bash
docker compose exec -T postgres pg_dump -U keelgate -Fc keelgate > keelgate.dump
```

**Restore.** Start only the database of a new install, load the dump, then start the rest and apply your files:

```bash
docker compose up -d --wait postgres
docker compose exec -T postgres pg_restore -U keelgate -d keelgate --clean --if-exists < keelgate.dump
docker compose up -d --wait
docker compose run --rm config apply /etc/keelgate/declared
```

**Rotate a service credential.** Delete its file in `/etc/keelgate/components`, run `gen-component-credentials.sh /etc/keelgate` again, then `docker compose up -d --force-recreate`.

**Renew the certificate.** Replace the two files and run `docker compose restart ingress`.

**Stop.** Remove the agent containers first, since Compose does not know them. The database and the declared state stay. The files in the agents' workspaces do not:

```bash
docker compose stop agents
docker ps -aq --filter label=keelgate.managed=true | xargs -r docker rm -f
docker compose down
```

**Uninstall.** Stop the platform, then delete its data. This cannot be undone:

```bash
docker compose down --volumes
docker network ls -q --filter label=keelgate.managed=true | xargs -r docker network rm
docker volume ls -q --filter label=keelgate.managed=true | xargs -r docker volume rm
```

**Upgrade.** See [Upgrade keelgate](upgrade.md).

**Use your own brand.** See [White-labelling](white-labelling.md).

## Trust a private certificate authority

When your OIDC provider uses a certificate from a private CA, the identity service and the console must trust it. Write `compose.override.yaml` next to `compose.yaml`. Compose reads it on its own:

```yaml
services:
  identity:
    environment:
      SSL_CERT_DIR: /usr/local/share/ca-certificates-extra:/etc/ssl/certs
    volumes:
      - /etc/keelgate/tls/ca.pem:/usr/local/share/ca-certificates-extra/ca.pem:ro
  frontend:
    environment:
      NODE_EXTRA_CA_CERTS: /usr/local/share/ca-certificates-extra/ca.pem
    volumes:
      - /etc/keelgate/tls/ca.pem:/usr/local/share/ca-certificates-extra/ca.pem:ro
```

A model provider behind a private CA needs the two `identity` settings on `inference-gateway`.

## Troubleshooting

| What you see | What to do |
|---|---|
| `set DB_PASSWORD in .env` | A required value in `.env` is empty. |
| `agents` stays unhealthy | Read `docker compose logs agents`. It names the engine check that failed and how to fix it. |
| `identity` stops with a permission error on a secret | The files in `/etc/keelgate` must be mode 644, in a directory of mode 700. |
| `apply` ends with resources `pending` | The output names what each one waits for, such as a model or a connection that is not declared. |
| `apply` ends with resources `refused` | The output gives the reason. Fix the file and apply again. |
| Sign-in says no tenant matches | The email domain is not in the tenant's `emailDomains`, or the tenant is not applied. |
| Sign-in cannot reach the provider | The host cannot reach `issuerURL`, or its CA is private. See [Trust a private certificate authority](#trust-a-private-certificate-authority). |
| A run stays `pending` and the `agents` log says `host memory budget exhausted` | It starts when other runs end. Trigger runs that finished their work end early for it; an idle run of a person holds its sandbox for 20 minutes by default. To start it sooner, end idle runs, use smaller environments, or raise `KEELGATE_HOST_MEMORY_BUDGET` on a host with memory to spare. |
| Port 443 or 80 is taken | Set `KEELGATE_HTTPS_PORT` and `KEELGATE_HTTP_PORT`. |

[Troubleshooting](../contributing/troubleshooting.md) covers the development stack.
