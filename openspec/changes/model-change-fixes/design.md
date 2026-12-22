# Design

## Context

`sessionRequest` in `run_scheduler.go` sends the model of the agent, and the session keeps it. `reconcileInferenceScopes` derives the inference scopes from the agent's current model. `roll` in `scaler.go` drains the instances of the old configuration for `drainGracePeriodSecs`. The run stores only a digest of its configuration, so today nothing knows which model an open run uses.

## Goals / Non-Goals

- An open run keeps its model after an edit.
- The old model leaves the grant without a further edit.
- No change of what a new run can use.

## Decisions

### The run records its model

`runs` gets a nullable column `model_id`. It is written where the digest is written, with the same rule: `InitRunAgentConfig` sets it before the session exists when it is empty, and `SetRunAgentConfig` replaces it with the one of the session that won. `sessionmanager.StartRecord` carries it beside the digest, so that a conflict reports the winner's model.

### The grant is the agent's scopes and the models of its open runs

`ensureAgentGrant` adds `modelUseScope` for each distinct `model_id` of the agent's runs that have not ended. It does so only when the agent's inference scopes are exactly those that `deriveInferenceScopes` gives for its current model. An administrator who names the scopes gets those scopes and no other.

The grant manager takes a narrow interface with this one query. The addition is not part of `EffectiveGrantScopes`: the digest, the preview of the access and the ceiling check describe the agent, not its open runs.

The addition runs under the grant lock like every other grant write. A run that starts with the old model at the moment of the edit is covered by the next pass, within a minute.

### Rejected

- Keeping the old scope for the length of the drain. It needs a time per scope, and it stays an hour when no run is open.
- Reading the model from the instances. They hold a hash of the framework and the model.

## Risks

- Any session of the agent can call the old model while an open run uses it. The agent held that right until the edit.
- A person who wants to stop the use of a model at once must end the open runs, or turn the model off in the model gateway.
