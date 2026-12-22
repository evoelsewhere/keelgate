# Troubleshooting local development

This guide covers the failures you are most likely to meet in the local Compose environment. For setup and the normal development loop, see [local development](local-development.md).

## Start with the environment

Before debugging an individual service, check that the container engine is up and that each layer of the stack is running.

```powershell
docker info --format '{{.ServerVersion}}'   # the engine answers
make ps                                     # the stack's services, then the agent and sandbox containers
make logs SERVICE=agents                    # follow one service
```

`make up` is idempotent. Re-running it is the first recovery step when setup stopped partway through or the stack drifted after an engine restart.

## Inspect a failing service

A service can be running while its health check fails or its container restarts. Read its state and its logs separately.

```powershell
docker compose --project-directory deploy/compose --env-file .env -f deploy/compose/compose.yaml -f deploy/compose/compose.dev.yaml ps
make logs SERVICE=<service>
docker inspect --format '{{.State.Health.Status}} {{.RestartCount}}' keelgate-<service>-1
```

The `migrate` service runs once and the others wait for it. When a service stays in `created`, read `make logs SERVICE=migrate` first. A service that reports `render-config` as its blocker means the config templates failed to render. Read `make logs SERVICE=render-config`.

If a service runs an older image than the one you built:

```powershell
make redeploy SERVICE=<service>
```

## `keelgate-agents` refuses to start

`keelgate-agents` checks the container engine at start and names the capability that is missing. The checks and what each one needs are in [Deploy keelgate](../guides/deployment.md#what-the-engine-check-covers).

- **Rootless Podman:** the memory controller must be delegated to your user. Run `cat /sys/fs/cgroup/user.slice/user-$(id -u).slice/cgroup.controllers` and add `memory` through a `systemd` drop-in for `user@.service` if it is missing.
- **Docker Desktop on Windows:** run the stack from a WSL2 distribution with Docker integration on, and keep the repository on the Linux file system.
- **Landlock:** the engine's kernel must have it. WSL2 kernels from 5.15 onward do. Run `uname -r` to check.

## An agent container cannot reach anything

Agent and sandbox containers have no route out by design. Everything they reach goes through the enforcement proxy.

```powershell
make logs SERVICE=egress-gateway      # denied requests name the source address and the reason
docker network inspect keelgate-t-<tenant>   # Internal: true, and the proxy is attached
```

A request from an address the registry does not hold is denied. That happens right after an unclean engine restart, when containers keep their address but the registry row is gone. Run `make down` and `make up` to rebuild the tenant network and its containers.

## `make auth` fails with `oidc_not_configured`

Identity builds its OIDC provider registry from the tenant registry that `keelgate apply` writes. The tenant file may not have been applied yet.

```powershell
make up                                # applies deploy/local again
make logs SERVICE=identity | Select-String 'OIDC provider|no tenants in registry'
```

If the logs contain `too many open files`, the engine's VM has exhausted its inotify instances. Identity uses file watchers to reload the registry. On Docker Desktop, raise the limit inside the VM or restart identity:

```powershell
docker run --rm --privileged alpine:3.20 sysctl -w fs.inotify.max_user_instances=1024
make redeploy SERVICE=identity
```

Run `make auth` again once the identity logs show that the OIDC provider has been initialised.

## `make auth` times out

The device code expired before the browser flow completed. Run `make auth` again and enter the new code. If authentication previously worked but the access token has expired, use `make auth-refresh`. If the refresh token has also expired, start again with `make auth`.

## Dex or glauth is unhealthy

Local accounts live in glauth and Dex authenticates them over LDAP. Both Compose services must be healthy for the browser sign-in flow to work.

```powershell
make ps
make logs SERVICE=dex
```

After fixing the cause, run `make up` and wait for both health checks to pass before running `make auth` again.

## The local HTTPS endpoint is unreachable

The local domain must resolve to `127.0.0.1`, the ingress must own host ports 80 and 443, and the certificate files must exist.

```powershell
dig +short local.keelgate.evoelsewhere.asia              # expected: 127.0.0.1
make logs SERVICE=ingress
```

Run `make setup-dns` if the name does not resolve. Some corporate DNS resolvers block public records that resolve to loopback addresses. The command reports the expected records and the available fixes.

If the ingress is not running, check whether another process holds port 443. On Linux and WSL2 run `ss -ltnp 'sport = :443'`. Set `KEELGATE_HTTPS_PORT` in `.env` to use another port.

If the browser reports a certificate error rather than a connection failure, regenerate and trust the local certificates, then restart the ingress and Dex:

```powershell
FORCE=1 make setup-tls
make down
make up
```

## A service cannot reach Postgres or Redis

Check the backing service first:

```powershell
make ps
make logs SERVICE=postgres
```

If the backing service is healthy but services started failing after an engine restart, run `make up` again. Do not use `make reset` unless you intend to delete local data: it removes the database, Redis and run volumes.

## Identity fails to parse the signing key

An error containing `failed to parse RSA private key` means `secrets/signing.key` is missing or invalid. Generate a new local key and recreate identity:

```powershell
make gen-signing-key
make redeploy SERVICE=identity
```

Regenerating the key invalidates platform tokens signed with the previous key. Run `make auth` again after the service is healthy.

## A query fails with `relation does not exist`

Check whether the service's migrations have been applied, then run the `migrate` service again:

```powershell
make migrate-status
make redeploy SERVICE=migrate
make up
```

If the migration is present but the error remains, confirm that the failing service is using the same database configured in the local environment before changing the schema.
