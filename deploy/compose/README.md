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
| `config-sync` | `keelgate sync-console`, the image of `config`: reads the integrations added in the console from `agents`, sends their webhook sources to `triggers` and writes their entries to the `registry` volume, with the credentials sealed. A removed connection or MCP server loses its scopes in every grant and role only once both this service and `keelgate apply` have written the `registry` volume, so a new volume beside an existing database takes nothing away. One that is still there and cannot be served, because its Secret is missing or its credential does not open, is out of use and keeps its scopes. It holds `KEELGATE_SECRETS_ENCRYPTION_KEY` and has no route out. |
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
