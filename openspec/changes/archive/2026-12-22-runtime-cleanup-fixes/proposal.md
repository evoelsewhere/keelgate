# Proposal

## Why

keelgate-agents creates and removes the containers of every tenant. When a removal fails or comes too early, nothing tries again until keelgate-agents restarts. Five defects follow. Each was proven with a test that fails today.

| # | Defect | Evidence |
| - | ------ | -------- |
| 1 | A sandbox outlives a run that ends while the sandbox starts. | A run completed during `ProvisionSandbox`. Its sandbox was created after the cleanup had run, and no later pass removed it. A sandbox can take minutes to start, because the first one of an environment pulls its image. |
| 2 | A sandbox outlives its run when its one removal fails. | The removal failed once with `context canceled`, which a caller that hangs up causes. The run was over, so nothing tried again. |
| 3 | An agent or pool container that could not be removed keeps running. | The engine refused one call during a removal. The instance stayed `draining` with a running container through three more scaler passes. |
| 4 | A tenant's pool stays empty for good. | The engine went away while a pool instance started. The row stayed `creating`, counts as a pool member, and is never replaced. An agent of the tenant that has no instance can then never start. |
| 5 | A recreated enforcement proxy is not attached to the tenant networks. | `make redeploy SERVICE=egress-gateway` recreates the proxy container, and so does an upgrade of its image. The new container is on no tenant network. The driver remembers a network as ready and never attaches it again, so every agent loses its only way out. |

A leaked container holds its share of the host memory budget, so agents of every tenant find less room. A leaked sandbox also keeps its network address, its exec token and the run's files, and it stops the tenant from being removed.

The change touches **who is this agent** and **how does it connect**: an address stands for a run only while the run lives, and the proxy is reachable from each tenant network.

## What Changes

- A sweep removes the sandbox of every run that ended, whatever left it behind.
- A removal that failed is tried again on the next pass of the scaler.
- A pool instance that failed to start no longer counts as a pool member.
- The driver checks on each pass that keelgate-agents and the proxy are attached to every tenant network, and attaches what is missing.

## Capabilities

### New Capabilities
- `runtime-instances`: when the containers of a run, an agent and a tenant are removed, and what keeps a tenant network usable.

### Modified Capabilities

None.

## Impact

- `backend/internal/agents/dockerruntime`: removal, the pool, the control attachments.
- `backend/internal/agents`: the reaper, the scaler's pass, one new query.
- `docs/adr/2026-12-15-docker-runtime.md`: an amendment.
- No API or configuration change.

## Out of Scope

- An engine that stays away. The passes keep trying and log it.
- Runs whose agent container is gone. The reaper already ends them.
