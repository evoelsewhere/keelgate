# Compose bundle

keelgate on one host: Docker Engine, Docker Desktop with the WSL2 backend, or rootless Podman, with Compose.

## Layout

```
deploy/compose/
├── compose.yaml          # services, networks, volumes, secrets
├── compose.dev.yaml      # development overlay: Dex, glauth, loopback ports, local CA, LGTM profile
├── .env.example          # host name, secrets, image tag, engine socket
├── gen-component-credentials.sh  # writes the component credentials and the verifier identity reads
├── config/               # one template per config module; render-config fills in the host name
├── haproxy/haproxy.cfg   # ingress: TLS termination and routing by host and path
└── dev/                  # Dex and glauth configuration for the overlay
```

## How it fits together

| Piece | What it does |
|-------|--------------|
| `render-config` | Substitutes `KEELGATE_HOST`, the API host, the image prefix, the tag and the memory budget into `config/*.yaml` and writes the result to the `config` volume. A file named `cmd.identity.yaml` becomes `/etc/keelgate/config/cmd/identity.yaml`, the path the service loader reads. |
| `migrate` | Runs every service's migrations once. The services wait for it. |
| `egress-gateway` | The enforcement proxy. It sits on the control, egress and every tenant network. It listens on the port of each platform route (`identity`, `inference-gateway`, `tool-gateway`, `keelgate-events`) under that alias on every tenant network, and dials the service as `<alias>.control` on the control network. It loads each tenant's policy bundle from `policy-service` and decides every request itself, reads the instance registry from `agents` and the tenant networks from the `tenant-networks` volume, and drops its cache when `agents` publishes a change on the Redis channel `keelgate:runtime:instances`. |
| `agents` | Starts agent and sandbox containers through `socket-proxy`, which holds the engine socket and forwards only container, network, volume and image calls. |
| `config-sync` | `keelgate sync-console`, the image of `config`: reads the integrations added in the console from `agents`, sends their webhook sources to `triggers` and writes their entries to the `registry` volume, with the credentials sealed. A removed connection or MCP server loses its scopes in every grant and role only once both this service and `keelgate apply` have written the `registry` volume, so a new volume beside an existing database takes nothing away. It holds `KEELGATE_SECRETS_ENCRYPTION_KEY` and has no route out. |
| `config` (profile `tools`) | `keelgate apply <dir>`: applies tenants, agents, models and roles from files. It deletes what the files no longer declare. A directory that declares nothing is refused while tenants are in service, since one that was not mounted looks the same; `--allow-empty` applies it. It writes the tenant registry to the `registry` volume, which identity, the policy service, triggers and events read. |
| `ingress` | HAProxy. `<host>` goes to the console, the API host (`api.<host>`, or `KEELGATE_API_HOST`) to the platform services by path. |

Tenant networks (`keelgate-t-<id>`) are not in `compose.yaml`: `keelgate-agents` creates them when a tenant is registered.

## Component credentials

Each control-plane component that calls another service exchanges a credential for a SYSTEM token at identity (`POST /api/v1/identity/exchange/component`). `gen-component-credentials.sh <dir>` writes one random secret per component to `<dir>/components/<component>`, mounted into that component as the Compose secret `component_credential` with `KEELGATE_COMPONENT_NAME` naming it, and writes `<dir>/component-credentials.json`, the SHA-256 digest of each secret, which identity mounts and rereads when it changes. `make up` runs it with `secrets/`; it never replaces a secret that exists. To rotate one, delete its file, run the script and recreate the services. Identity does not start without the verifier file.

## Run it

For development use `make up` from the repository root, which builds the images and applies this bundle with the overlay. To run the bundle on its own:

```powershell
cp .env.example .env   # then fill in the values
docker compose up -d --wait
```

`make bundle` validates `compose.yaml` without starting anything.

## Pause new runs before a deployment

A run whose container is replaced has an hour to finish. To deploy in a quiet moment, pause new runs first, on the page
Platform settings or with these calls. Runs at work go on, and new ones wait in the queue. The token is a personal access
token with `platform:settings:write`, of a person in the organization that manages the platform.

```bash
PAUSE="https://$KEELGATE_API_HOST/api/v1/identity/platform-settings/run-pause"
AUTH="Authorization: Bearer $KEELGATE_TOKEN"

# Everybody can read the reason. minutes is 120 when left out, and 1440 at most.
curl -fsS -X PUT "$PAUSE" -H "$AUTH" -H "Content-Type: application/json" \
  -d '{"reason":"Deployment of version 1.4","minutes":60}'

# Wait up to 30 minutes for the runs at work. The first look comes after 10 seconds, when a run that was
# starting as the pause began is counted too.
for _ in $(seq 180); do
  sleep 10
  [ "$(curl -fsS "$PAUSE" -H "$AUTH" | jq .runs_at_work)" = 0 ] && break
done

docker compose up -d --wait

curl -fsS -X DELETE "$PAUSE" -H "$AUTH"
```

The pause is a row in Postgres, so it holds while the services restart, and it ends at its time when the last call does not
come. `runs_at_work` counts the runs of every organization that are starting, work a turn or finish one. A run that waits for
a reply does not count. A pause cannot be declared in a file, which would pause again each time it is applied.
