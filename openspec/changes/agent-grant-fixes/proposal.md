# Proposal

## Why

An agent's grant in the policy service decides what the agent can do. It must follow the agent's configuration. Seven defects leave the two apart, some of them for good. Each was proven with a test that fails today.

| # | Defect | Evidence |
| - | ------ | -------- |
| 1 | One edit undoes another. | An edit reads the agent, changes its fields and writes the whole row. A rename that overlapped with the removal of a tool put the tool back, in the row and in the grant. |
| 2 | An edit answers success although its grant was not written. | The grant is written once in the background. With the policy service away for a moment, an edit that removed a tool answered 200. The agent kept the tool until its next edit or a restart. An environment edit has the same gap for every agent that uses it. |
| 3 | An older grant can win. | Two edits in a row write their grants in the background, each from its own copy of the agent. When the first write ended last, the row held no tool and the grant held one. |
| 4 | A grant that could not be deleted is reported as done. | An edit creates the new grant and deletes the old one. The delete answered 503, and the call returned no error. The agent held both grants, so it kept the removed access. The comment says that the next reconcile retries it, but there is none. This covers declared agents too. |
| 5 | A connection never reaches the agents that were created before it. | The host of a connection is part of the grant. An agent whose grant was written before the connection was declared, or before its address changed, cannot reach the host. Nothing writes the grant again. |
| 6 | An agent can stay in `provisioning` for good. | A restart of keelgate-agents during the creation left the agent in that state. The startup pass reads only active agents, and `keelgate apply` does not apply the same generation again. |
| 7 | An agent that is being deleted gets a grant again. | An edit during the deletion was accepted and wrote a new grant after the old one was removed. A creation that ends during the deletion does the same. The next agent with that name in the tenant starts with those rights. |

The change touches **what can it access**: the rights an admin removes are gone when the edit says so.

## What Changes

- An edit of an agent and the write of its grant are one step. When the grant cannot be written, the edit fails and nothing is saved.
- Edits of one agent run one after the other, each on the current agent.
- keelgate-agents compares the grant of every active agent with its configuration each minute and corrects it.
- A creation that a restart interrupted goes on.
- An agent that is being deleted accepts no edit and gets no grant.

## Capabilities

### New Capabilities
- `agent-grants`: how an agent's grant follows its configuration.

### Modified Capabilities

None.

## Impact

- `backend/internal/agents`: the agent and environment services, the grant manager, the run scheduler's provisioning, the startup pass.
- `docs/adr/2026-05-11-agent-identity-and-policy-provisioning.md`: an amendment.
- An agent edit waits for the policy service, and answers 503 while it is away. It answered 200 before. An edit of an agent that is being deleted answers 409.
- No schema and no configuration change.

## Out of Scope

- A budget that was set at the creation of an agent whose creation a restart interrupted. The budget is stored in the grant only, so it is lost with it.
- Grants of trigger principals and users.
