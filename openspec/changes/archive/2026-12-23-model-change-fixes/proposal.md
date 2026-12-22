# Proposal

## Why

A person can change the model of an agent while runs are open. The instances of the old model then drain for up to one hour, so that these runs can finish. One defect takes that away. It was proven with a test that fails today.

| # | Defect | Evidence |
| - | ------ | -------- |
| 1 | A change of the model breaks the open runs of the agent. | A session keeps the model it started with. The edit replaces the scope of the old model in the agent's grant at once. After a change from `anthropic/sonnet` to `anthropic/opus`, the grant held only `inference:anthropic:opus:use`. The next model call of an open run is refused with 403, long before the drain ends. |

The change touches **what can it access**: a run may use the model it was started with, until it ends, and no longer.

## What Changes

- A run records the model its session started with.
- The grant of an agent also holds the models of its open runs. The pass that compares grants each minute removes such a scope after the last of these runs ended.
- When the scopes of the agent name its models explicitly, nothing is added.

## Capabilities

### New Capabilities
- `model-change`: what a change of an agent's model means for its open runs.

### Modified Capabilities

None.

## Impact

- `backend/internal/agents`: the start of a run, the grant, one query.
- `backend/cmd/keelgate-agents/migrations`: one column on `runs`.
- `docs/adr/2026-05-11-agent-identity-and-policy-provisioning.md`.

## Out of Scope

- Tools, connectors and hosts. A person who takes one of these away wants it gone at once, also for open runs.
- Runs that were started before the update. They have no recorded model.
