# Proposal

## Why

`keelgate apply` turns a directory of files into tenants, agents, triggers, roles and credentials. A review found six defects. All were proven with tests that fail today.

| # | Defect | Evidence |
| - | ------ | -------- |
| 1 | The items of a removed tenant can stay for good. | The run learns of a removed tenant only from the tenant registry of the last run, and it writes the new registry before it deletes. When one service is away, or refuses a delete for now, the run says so. The next run no longer knows the tenant, exits with 0 and deletes nothing. The same happens after a run with `--prune=false`. The guide says to run the command again later. |
| 2 | A secrets directory that is not mounted ends sign-in for confidential tenants. | The client secrets file is written without the tenant. The guide promises that a missing Secret takes nothing down, and every other kind keeps its credential. |
| 3 | A line break at the end of a client secret file is sent as part of the secret. | A Secret file written with `echo` or an editor ends with a line break. The other credentials drop it. The identity provider refuses the sign-in. |
| 4 | An integration loses its webhook address while the triggers service is away. | One run without an answer from that service writes an empty `webhook_path`, although the address is unchanged. |
| 5 | A role for an unknown tenant is ignored. | A `PolicyRole` in the system namespace names its tenant in `spec.tenant`. With a typing error in the name, the run reports success and applies nothing. The people get no access, and no line says why. |
| 6 | A failed removal of account links is not reported. | The accounts linked through a removed integration stay linked, and the run exits with 0. ADR `2026-12-01-integration-account-links-and-run-attribution` logs the failure and relies on the next run of a loop. A single `keelgate apply` has no next run. |

The change touches **who is this agent** (sign-in, account links) and **what can it access** (roles, leftovers of a removed tenant).

## What Changes

- A run remembers the tenants it still has to clean up until nothing of them is left.
- A client secret is kept and trimmed under the same rule as every other credential.
- An integration keeps its webhook address while its source is declared.
- A `PolicyRole` that names a tenant the directory does not declare fails to load, like any other resource in a wrong namespace.
- A failed removal of account links makes the run exit with 1.

## Capabilities

### New Capabilities
- `declared-apply`: what a run of `keelgate apply` cleans up, keeps and reports.

### Modified Capabilities

None. No spec covers this area yet.

## Impact

- `backend/internal/platform/declarative/apply/` and `backend/internal/platform/declarative/manifest/`.
- One more file in the output directory, read only by the command. It holds tenant ids and no secret.
- `docs/guides/declarative-resources.md`, `docs/guides/tenants.md` and one amendment to ADR `2026-12-01-integration-account-links-and-run-attribution`.

## Out of Scope

- Sessions of people whose tenant is removed.
- Resources of a suspended tenant. They are deleted, as the guide says.
