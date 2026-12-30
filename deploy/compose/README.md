# Compose bundle

keelgate on one host: Docker Engine, Docker Desktop with the WSL2 backend, or rootless Podman, with Compose.

## Layout

```
deploy/compose/
├── compose.yaml          # services, networks, volumes, secrets
├── compose.dev.yaml      # development overlay: Dex, glauth, loopback ports, local CA, LGTM profile
├── .env.example          # host name, secrets, image tag, engine socket
├── gen-component-credentials.sh  # writes the component credentials and the verifier identity reads
├── Makefile              # make backup and make restore
├── backup.sh             # what they run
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
| `backup` (profile `tools`) | `migrate backup`: writes and reads the encrypted backup file, without a network. `backup.sh` runs it ([Back up and restore](#back-up-and-restore)). |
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

`make bundle` validates `compose.yaml` without starting anything. It needs no `.env`: the keys that `.env.example` leaves empty get stand-ins. CI runs it for a change in `deploy/compose`.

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

## Images of old releases

keelgate deletes no image, so those of earlier releases stay on the host, the ones of sandboxes and software included. After
an update, `docker image prune` removes those that lost their tag, as with `KEELGATE_TAG=latest`. With a fixed tag it takes
`docker image prune -a`, which removes every image that no container uses at that moment, also those of other programs on
the host. What a later sandbox needs is pulled again.

## Logs

Docker keeps at most 3 files of 20 MB of the log of each service, and 2 files of 10 MB for each agent and sandbox
container. The oldest lines go first. The limit of a service counts from the time its container is created again, which
`docker compose up -d` does once after an update to a release that has it.

The services of the bundle name the driver `json-file`, also where the engine has another default. To send their logs
elsewhere, name that driver for each service in a file `compose.override.yaml` next to `compose.yaml`, which
`docker compose` reads by itself:

```yaml
x-log: &log
  logging: {driver: journald}
services:
  identity: *log
  postgres: *log
```

Agent and sandbox containers follow the engine: with a default driver other than `json-file` or `local` they get no limit
of their own.

## Messages and events of old runs

keelgate keeps every run with its messages, tool calls and results, which hold what the agents read. On a small disk they
are likely what grows most. **Platform settings > Messages and events of old runs** deletes them some days after a run ended.
It is off by default. Turned on, it deletes those of every older run in every organization within the hour, and that cannot
be undone. The run stays, with its first message, summary, cost and grades, and its page says that the rest was deleted.
[What stays and what waits](../../backend/cmd/keelgate-agents/README.md#how-long-the-messages-and-events-of-a-run-are-kept).

To set it in a file instead, which the console then shows read-only, add this to `config/cmd.keelgate-agents.yaml`:

```yaml
runRecords:
  keptDays: 90   # 7 to 3650, or 0 to keep them for good
```

**A backup keeps what it holds.** Messages and events that were deleted since are in it until the file is deleted, on every
machine it was copied to. A restore brings them back, and the next cleanup deletes them again when the setting in the backup
says so.

## Back up and restore

```bash
make backup                                                    # writes backups/keelgate-<time>.tar.age
make restore FILE=backups/keelgate-20261225T030000Z.tar.age    # on an install without data
make restore FILE=... REPLACE=1                                # deletes the data of this install and puts the backup in its place
```

Run them in this folder. In a clone of the repository they work from the root too, for the development stack. They need Docker and `sh` on the host (`./backup.sh backup` does the same where `make` is missing), and ask for a passphrase of 12 characters or more. The services keep running during a backup, and stop for a restore.

### What the file holds

| In the file | Not in the file |
|-------------|-----------------|
| The Postgres database of all services, as it was at one moment | The keys of `.env`, and the passphrase |
| The `registry` volume: tenants, connections and secrets `keelgate apply` wrote | The signing key and the component credentials |
| The CA of each tenant | Redis: caches and counters, which fill again, and the registrations of MCP clients, which connect again |
| The TLS certificate and its key | The workspaces of runs (volumes `kg-*`), and the images |

**Keep these in another place than the backups**, such as a password manager. Without them a backup is lost, or a part of it:

| Keep | Without it |
|------|------------|
| The passphrase | Nobody can open the file. |
| `KEELGATE_SECRETS_ENCRYPTION_KEY` | The credentials saved in the console do not open: model providers, integrations, connections, MCP servers. |
| `KEELGATE_TRIGGERS_ENCRYPTION_KEY` | The signing secrets of webhook sources do not open. |
| `KEELGATE_HOST` | Webhook addresses and sign-in redirects name the old host. |
| The signing key and `BFF_SESSION_SECRET` | New ones work. Everyone signs in again. |

`DB_PASSWORD`, `REDIS_PASSWORD` and the component credentials may be new on another host.

The file is encrypted with [age](https://age-encryption.org), which also finds a changed or cut file. The `age` program opens it without keelgate: `age -d <file> | tar x`, then `sha256sum -c SHA256SUMS` and `cat postgres/*.dump` for `pg_restore`.

### Every night, and on another machine

Write the passphrase to a file only its owner can read, and add a line to the crontab of a user who may use Docker:

```bash
install -m 600 /dev/null /etc/keelgate/backup.passphrase    # then write the passphrase into it
```

```cron
KEELGATE_BACKUP_PASSPHRASE_FILE=/etc/keelgate/backup.passphrase
0 3 * * * cd /opt/keelgate && make backup >>/var/log/keelgate-backup.log 2>&1 && rsync -a backups/ backup@other-machine:keelgate/
```

A backup on the same disk is gone with the disk, so **copy it to another machine**, as `rsync` does here. Without `--delete` the other machine keeps files longer than this one. The command ends with an error when there is no new file. The platform settings of the console say when the last backup was made, and warn when it is more than 2 days old. Restore a backup on a spare host from time to time: only that shows that it works and that the keys are at hand.

| Setting, in `.env` or the environment | Default |
|---------|---------|
| `KEELGATE_BACKUP_PASSPHRASE_FILE` | none: the passphrase is typed |
| `KEELGATE_BACKUP_DIR` | `backups`, next to `compose.yaml`. Give a full path. |
| `KEELGATE_BACKUP_KEEP` | `7`. Older files are deleted, and only those listed in `.keelgate-backups` of that folder, which are the ones the command made there. |

**Before an update**, run `make backup` and then change the release. The migrations of a new release run when it starts, and an older release cannot read a newer database.

### Restore

On another host, unpack the same release or a later one, and write `.env` with the encryption keys and the host name of the old install. Add the signing key, and run `gen-component-credentials.sh`. Do not start the install before. Then run `make restore`. It

1. reads the whole file, and refuses a wrong passphrase, a damaged file, a database newer than the release, other encryption keys, an install with data, and a host that lacks a file the services need. Nothing is changed until here.
2. loads the database beside the one in use. For a time the host needs the space of both.
3. stops the services, and swaps the database, the registry and the CAs.
4. writes the TLS certificate if this host has none, and starts the services, which migrate an older database.

If the old encryption keys are lost, `LOST_KEYS=1` restores the rest, and the credentials the command lists must be entered again. A restore that fails says what the install runs on and how to go on. The same command can always be run again, with `REPLACE=1`.

A restore goes back in time. Messages and events of old runs that were deleted since are back, as is the setting that deletes them. **Access revoked after the backup is valid again**, so revoke it again. Webhooks and events that waited at the time of the backup are handled again, also if they were handled since. Runs that were at work end as failed.
