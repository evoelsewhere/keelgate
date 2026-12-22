# Design

## Context

`Run` reads the ids of the last registry, writes the new registry, applies, writes the other files and prunes. The services list declared items only by tenant, so a tenant whose id is lost cannot be cleaned up.

## Decisions

### A file keeps the tenants to clean up

The run writes `removed-tenants.json` to the output directory before it writes the registry. It holds the ids that the last registry or this file named and that the directory does not declare as active: a suspended tenant leaves the registry too, and its items are deleted. After the prune, an id leaves the file when every list for it succeeded and every delete went through. With `--prune=false` the ids stay.

The tenant's network is deleted only after its last item. A tenant with a failed list or delete keeps its network until the next run.

The alternative was to find removed tenants by their Docker networks. A tenant may have items and no network, for example when no subnet was free, so that way is incomplete.

### A client secret follows the rule of `lastapply.go`

The secret of the last apply is kept when the Secret or its key is missing and the tenant still has the same issuer and client id. With another issuer or client id it is not kept, so an old secret never goes to a new provider. The tenant itself stays in the registry in both cases, because its agents and roles do not depend on sign-in. The run reports the problem and exits with 1.

One line break at the end is removed, as `mcpCredential` does. Other white space is part of the secret.

### The webhook address comes from the last entry when the service gives none

The run uses the id from the triggers service. Without one, it keeps the `webhook_path` of the last entry with the same uid. An integration that no longer has a source has no address.

## Risks

- A person who edits `removed-tenants.json` by hand could name a declared tenant. The run ignores the ids of active tenants.
