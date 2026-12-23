# Local development

Local development runs keelgate as a Docker Compose stack on your machine ([Docker runtime](../adr/2026-12-15-docker-runtime.md)).

## Prerequisites

- Go 1.27.4 or later
- A container engine with Compose: Docker Engine on Linux, Docker Desktop with the WSL2 backend on Windows, or rootless Podman. Give it at least 4 CPUs and 8 GiB.
- Make
- nvm

On Windows, work inside a WSL2 distribution (Ubuntu 24.04 or later) and keep the repository on the Linux file system, not under `/mnt/c`. Enable WSL integration for the distribution in Docker Desktop, or run Docker Engine inside it.

`make setup` installs Node (`>=24 <25`) and pnpm (`>=10 <11`) through nvm and Corepack, plus `golangci-lint`, `gitleaks` and `buf`. On macOS it also installs `mkcert`.

It also runs `mkcert -install`. That adds a local CA to your system trust store and prompts for your password once. Your browser then trusts `https://local.keelgate.evoelsewhere.asia`.

### Linux and WSL2

`make setup` runs `setup-tls` and writes `secrets/tls.crt`, `secrets/tls.key` and `secrets/mkcert-ca.pem`.

- **With `mkcert` on `PATH`:** `setup-tls` uses it. If `mkcert -install` cannot write to the trust store, the script continues and prints a warning. Run `mkcert -install` yourself, then `FORCE=1 make setup-tls`.
- **Without `mkcert`:** `setup-tls` creates a local CA with `openssl`, limited to the local domain (`KEELGATE_LOCAL_DOMAIN`, default `local.keelgate.evoelsewhere.asia`) and its subdomains, and signs the server certificate with it.

`mkcert-ca.pem` is the CA that identity and the frontend trust to verify Dex. The development overlay mounts it into both containers.

On WSL2 the browser runs on Windows, so the CA must also be in the Windows trust store. Import `secrets/mkcert-ca.pem` into "Trusted Root Certification Authorities", or run `mkcert -install` on Windows and copy its `rootCA.pem` over `secrets/mkcert-ca.pem`.

The sign-in page fetches Dex's discovery document from `https://dex.<domain>:5556`. Without a trusted CA it shows "Unable to reach the sign-in provider".

With SELinux enforcing, add `:z` to the bind mounts you change in `deploy/compose/compose.dev.yaml`.

## Set up

```powershell
make setup
```

- `env`: Generates `.env` with machine-local secrets. No-op if `.env` exists.
- `install-tools`: Installs `golangci-lint`, `gitleaks`, `buf` and the protoc plugins.
- `tidy`: `go mod tidy`.
- `frontend-install`: Enforces Node 24 and pnpm 10, runs `pnpm install`.
- `hooks`: Installs the git pre-commit hooks and configures commit signing with your SSH key.
- `setup-dns`: Verifies `*.local.keelgate.evoelsewhere.asia` resolves. It is a public wildcard record. Nothing to configure.
- `setup-tls`: Generates TLS certificates for the local domain with `mkcert`, or with an `openssl` CA on Linux without it.

## Start keelgate

```powershell
make up
```

`make up` is idempotent. Run it again whenever the stack drifts. It runs the following steps:

- Generates `secrets/signing.key`, `secrets/config.credential` and the component credentials on first run, and the TLS files through `setup-tls`.
- Builds the images the engine lacks (`make images`).
- Starts the Compose stack with the development overlay and waits until every service is healthy: Postgres, Redis, glauth, Dex, the one-shot `migrate`, the platform services and the ingress.
- Applies `deploy/local/tenants` and `deploy/local/declarative` with `keelgate apply`: the example tenant and an example of the common resource kinds.

Endpoints once it finishes:

- Dashboard: `https://local.keelgate.evoelsewhere.asia`
- Backend API: `https://api.local.keelgate.evoelsewhere.asia`
- Grafana: start the `observability` profile (`make up` with `COMPOSE_PROFILES=observability`), then open `http://localhost:3000`

`KEELGATE_LOCAL_DOMAIN` in `.env` sets the domain these endpoints use and defaults to `local.keelgate.evoelsewhere.asia`. The dashboard is at `https://<domain>`, the API at `https://api.<domain>` (or `KEELGATE_API_HOST`, which `setup-tls` puts on the certificate) and Dex at `https://dex.<domain>:5556`. A subdomain such as `fix-123.local.keelgate.evoelsewhere.asia` resolves to `127.0.0.1` through the same record, so two stacks need different domains and different ports.

The ingress publishes ports 443 and 80. If something else on your machine holds one of them, set `KEELGATE_HTTPS_PORT` and `KEELGATE_HTTP_PORT` in `.env`.

Other commands:

```powershell
make ps       # the stack's services and the agent and sandbox containers it started
make logs     # follow the logs; SERVICE=<name> narrows them to one service
make down     # stop the stack and the containers it started; keeps data
make reset    # DESTRUCTIVE: delete every volume (database, Redis, run and sandbox volumes), then start again
```

## Sign in

```powershell
make auth
```

Runs the Device Authorization Grant. Open the printed URL, enter the code, and log in. The token pair is written to `/tmp/keelgate_credentials.json`.

Local accounts are backed by `glauth` and surfaced to Dex over LDAP. Their default password is `password`.

| Account | Roles | Use it for |
|---|---|---|
| `dev@local.keelgate.evoelsewhere.asia` | `platform-admin`, `engineer` | The admin. Policy administration and everything else. |
| `engineer@local.keelgate.evoelsewhere.asia` | `engineer` | Checking what a regular engineer can and cannot do. |

Access tokens last 15 minutes unless you change `accessTokenTtlMinutes` in `deploy/compose/config/internal.identity.yaml`. `make auth-refresh` rotates the pair when one expires. If the refresh token has expired too, run `make auth` again.

## Using your token

`/tmp/keelgate_credentials.json` holds the access and refresh token pair. Anything that calls the platform outside the browser reads the access token from there.

`$KEELGATE_TOKEN` is not exported into subprocess shells. Read it from the file.

The local certificates come from a private CA. `curl` needs `-k`, and any other client needs `secrets/mkcert-ca.pem` or TLS verification off.

A `403` on a route you expected to reach means your principal lacks its scope. [Policy and roles](../guides/policy-and-roles.md) covers grants, roles, and the `platform-admin` bootstrap.

## Deploying a change

Compose does not hot-reload your local changes. `make redeploy` builds the image again and recreates the container.

```powershell
make redeploy SERVICE=identity   # rebuild and recreate one service
make test                        # unit tests, no containers needed
make check                       # the fast commit checks for the parts the change touches
make check-all                   # every check, unscoped; green CI is the full gate
```

A migration reaches the database when `migrate` runs, so after adding one run `make redeploy SERVICE=migrate` and then `make up`.

## Redeploy reference

| Command | Does |
|---|---|
| `make redeploy SERVICE=<name>` | Build the image, then recreate its container. |
| `make redeploy SERVICE=session-manager` | Build the image. `keelgate-agents` starts session-manager containers itself, so the next one uses the new image. |
| `make redeploy-list` | List every service `make redeploy` knows. |
| `make images` | Build every image the stack runs. |
| `make bundle` | Validate `deploy/compose/compose.yaml` without starting anything. |

## Changing platform settings

Each service reads YAML modules from `deploy/compose/config/`. Edit the module and run `make up`, which renders the files again. Then recreate the service that reads it, because a running service keeps its settings:

```powershell
make up
make redeploy SERVICE=agents
```

[Configuration](configuration.md#rendered-config-files) explains the files.

## Database migrations

Each table-owning service keeps its [Goose](https://github.com/pressly/goose) migrations under `backend/cmd/{service}/migrations/`. `backend/cmd/migrate` embeds all of them and applies them as one set. In the stack it runs as the one-shot `migrate` service that every other service waits for. Locally you can run it with `go run`.

**Never write migration files by hand.** Generate them:

```powershell
make migrate-create service=keelgate-agents name=add_agent_sessions
```

Both `service=` and `name=` are required. It writes a timestamped file with the `-- +goose Up` and `-- +goose Down` annotations pre-populated.

| Command | Does |
|---|---|
| `make migrate-create service=X name=Y` | Generate a new migration file for a service. |
| `make migrate-lint` | Check every migration against the content rule. Part of `make check`. |
| `make migrate-status` | Show applied and pending migrations against the compose Postgres. |
| `make redeploy SERVICE=migrate` | Rebuild the migrate image. The next `make up` applies the migrations. |

`make up` applies the schema through the `migrate` service, including after `make db-reset`.

Migrations are DDL only: no `INSERT` or `DELETE`, an `UPDATE` only alongside an `ALTER TABLE` on the same table in the same file. There should be nothing in `Down` that changes rows, and table modifications should be isolated from other changes.

`Down` sections exist for local development only. To roll back one migration against the compose Postgres:

```powershell
cd backend && KEELGATE_MIGRATE_ALLOW_DOWN=1 APP_ENV=local DB_PASSWORD=keelgate go run ./cmd/migrate down
```

`APP_ENV=local` reads the compose Postgres address from `backend/internal/platform/storage/config/local.yaml`.

## Environment configuration

`.env` is generated by `make setup`, machine-local, and gitignored. It holds the values that cannot have a shared default:

| Variable | Source | Purpose |
|---|---|---|
| `DB_PASSWORD` | Fixed default `keelgate` | Postgres password. Baked into the volume at first initialisation. Changing it requires `make reset` first. |
| `REDIS_PASSWORD` | Fixed default `keelgate` | Redis password. |
| `BFF_SESSION_SECRET` | Generated with `openssl rand -base64 32` | Signs the frontend iron-session cookie. |
| `KEELGATE_TRIGGERS_ENCRYPTION_KEY` | Generated with `openssl rand -base64 32` | Encrypts stored trigger credentials. `keelgate-triggers` fails to start without it. |
| `KEELGATE_SECRETS_ENCRYPTION_KEY` | Generated with `openssl rand -base64 32` | Encrypts the credentials added in the console. `inference-gateway`, `keelgate-agents` and `config-sync` fail to start without it, and Compose refuses to start the bundle. `make up` adds it to an existing `.env`. |

`.env.example` lists the optional overrides, and `deploy/compose/.env.example` lists the settings of the bundle. Copy a line into `.env` only when you need to change it.

The signing key is a file rather than an env var. `secrets/signing.key` holds a 4096-bit RSA private key, generated on first `make up`. Regenerate it with `make gen-signing-key`.

## Running tests

```powershell
make test                # unit tests, no containers required
make test-integration    # authz tests against the running stack
```

`make test-integration` (`//go:build integration`) is not run by CI or `make check`. It needs the stack up and a fresh token:

```powershell
make up
make auth
make test-integration
```

### Postgres-backed repository tests

Repository tests that hit a real database are gated on `KEELGATE_TEST_DB_URL` and skip when it is unset. `make test-postgres` runs them against a `keelgate_test` database on the local Postgres, apart from the database the stack uses.

```powershell
make test-postgres
```

## Using a real OIDC provider

OIDC configuration is per tenant, declared in the tenant file.

Local tenants are `KeelgateTenant` files under `deploy/local/tenants/`, applied by `keelgate apply`. To bind a tenant to Microsoft Entra or any OIDC-compliant provider, edit the tenant's `spec.oidc`:

```yaml
spec:
  oidc:
    issuerURL: "https://login.microsoftonline.com/{tenant-id}/v2.0"
    clientID: "{your-application-client-id}"
    emailDomains: ["yourcompany.com"]
    scopes: [openid, profile, email, groups]
```

Then run `make up`, which applies the file again.

The backend discovers the provider's endpoints from its `/.well-known/openid-configuration` document.

> **Entra application requirements**: the registered dev application must have the `urn:ietf:params:oauth:grant-type:device_code` grant type enabled under Authentication, Advanced settings, Allow public client flows for the Device Authorization Grant.

## Driving the keelgate MCP locally

The stack runs `keelgate-mcp` behind the tool gateway. With keelgate running, point an MCP client at the gateway's OAuth endpoint:

```json
{
  "mcpServers": {
    "keelgate": {
      "url": "https://api.local.keelgate.evoelsewhere.asia/v1/mcp/keelgate",
      "type": "streamable-http"
    }
  }
}
```

The client runs the MCP OAuth flow and opens the consent screen in your browser. Approve the tools and it connects.

## Registering a Kubernetes connection

Agents can work against a Kubernetes cluster you own through a `Connection` with the `kubernetes` adapter. `deploy/local/connections/kubernetes.yaml` is a template. Copy it to `deploy/local/declarative/my-cluster.yaml`, which `make up` applies, and work through these steps. Do not commit the copy: it holds a token.

1. **Name it.** `metadata.name` identifies the target cluster (not the adapter); a tenant can register more than one `adapter: kubernetes` connection.
2. **Provision a bearer token** against the target cluster, with least-privilege RBAC:
   ```bash
   kubectl create serviceaccount keelgate-agent -n default --context <target-cluster-context>
   kubectl create clusterrolebinding keelgate-agent-view \
     --clusterrole=view --serviceaccount=default:keelgate-agent --context <target-cluster-context>
   kubectl create token keelgate-agent --duration=8760h --context <target-cluster-context>
   ```
   Put the token in the copy as a `Secret` document. Its name and key are the connection's `secretRef` and `secretKey`:
   ```yaml
   apiVersion: v1
   kind: Secret
   metadata:
     name: my-cluster-token
     namespace: keelgate-tenant-example
   stringData:
     token: <the token>
   ---
   ```
3. **Get the target cluster's CA cert** and put it inline in `spec.caCert` (it's not a secret):
   ```bash
   kubectl config view --raw \
     -o jsonpath='{.clusters[?(@.name=="<target-cluster-context>")].cluster.certificate-authority-data}' \
     | base64 -d
   ```
4. **Set `spec.baseHost`** to the DNS name and port of the API server, such as `kubernetes.example.com:6443`. The name must be on the server's certificate. An IP address is rejected.
5. **Apply it** with `make up`.

[Register a connection](../guides/register-connection.md) covers the resource and the access agents need.

## Troubleshooting

See [troubleshooting](troubleshooting.md).
