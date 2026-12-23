# Upgrade keelgate

A release ships one Compose bundle that runs the images of that release. An upgrade applies the database migrations before it changes any service. Each release's schema works with the binaries of the release before it, so a failed upgrade can go back to the previous bundle.

The following guide assumes keelgate is already installed. See [Deploy keelgate](deployment.md) for the install.

## Before you upgrade

Each release's `compatibility.yaml` lists the container engines, Compose and PostgreSQL versions it supports. Read it with the release notes on GitHub. Upgrade anything the new release no longer supports first.

You can upgrade from any earlier release straight to the target. The migration applies every pending change in one pass.

A release with model providers or GitHub in the console needs `KEELGATE_SECRETS_ENCRYPTION_KEY` in `.env`. Set it once, before you start the new bundle, and back it up with the database. The bundle does not start without it. Add the line that this prints to `.env`:

```bash
echo "KEELGATE_SECRETS_ENCRYPTION_KEY=$(openssl rand -base64 32)"
```

A release with GitHub in the console also adds the `config-sync` service, which `docker compose up` starts. It writes to the `registry` volume beside `keelgate apply`, and each waits for the other. Do not run an older `config` image against the upgraded volume: it would drop the integrations added in the console until `config-sync` writes them again.

## Upgrade the bundle

Unpack the new bundle next to the old one, copy your `.env` into it, and start it:

```powershell
tar -xzf keelgate-compose-<target>.tgz
cp keelgate-compose-<current>/.env keelgate-compose-<target>/.env
cd keelgate-compose-<target>
docker compose up -d --wait
```

Compose runs `migrate` first and recreates only the services whose image changed. `keelgate-agents` then replaces the agent containers with ones on the new image. It takes the containers that hold no run first, and an agent keeps its old container until a new one serves. A run that is still going gets up to an hour to finish before its container is removed.

If your `.env` sets `KEELGATE_TAG`, change it to the new release or remove it. The bundle already names its own.

If you use a [theme](white-labelling.md), keep the theme file in the same place on every upgrade. Keep `KEELGATE_HOST` unchanged: tokens and cookies carry it.

Once the services are healthy, check the platform the same way as after the install. See [Verify the installation](deployment.md#verify-the-installation).

## When a migration fails

A failed `migrate` service stops the upgrade before any other service changes. The current release keeps serving. Read its output to find the cause:

```powershell
docker compose logs migrate
```

Fix the cause, then run `docker compose up -d --wait` again.

## Roll back

keelgate supports rolling back to the previous release only. Start the previous bundle:

```powershell
cd ../keelgate-compose-<previous>
docker compose up -d --wait
```

A rollback reverts keelgate's services. The database schema stays at the newer release, and the previous release's binaries run against it. keelgate never runs a down migration.

## References

- [Database migrations](../adr/2026-09-10-database-migrations.md): the compatibility contract and the migration service.
- [Docker runtime](../adr/2026-12-15-docker-runtime.md): the bundle and the engines it supports.
