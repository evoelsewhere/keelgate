# Declarative resource examples

These files define examples of the common resource kinds for the local example tenant. Every name starts with `gitops-` to stay clear of items built in the dashboard. The GitHub `Integration` and its Secret are the exceptions and take the name of the organization, `github-example-org`. [Declarative resources](../../../docs/guides/declarative-resources.md) describes each kind.

Each provider model can be the route of one virtual model only. If a dashboard-built virtual model already routes to `us.anthropic.claude-sonnet-5-5`, pick another `modelID`.

`make up` applies them together with `deploy/local/tenants/`. To apply both again without the other steps of `make up`:

```powershell
docker compose --project-directory deploy/compose --env-file .env -f deploy/compose/compose.yaml -f deploy/compose/compose.dev.yaml run --rm config apply /etc/keelgate/declared
```

The last line of the output counts the resources that were applied, pending and refused. A line above it names each one that was not applied and says why.

The order of the files does not matter. Remove a file and apply again to delete what it declared.
