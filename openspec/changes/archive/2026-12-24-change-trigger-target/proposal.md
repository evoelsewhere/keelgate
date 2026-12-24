## Why

A person who wants a model to choose the agent of an existing trigger finds no field for it. The target is fixed at creation, so they must build a second trigger with the same filters, senders and prompt, turn the first one off and lose its history. The console cannot change the candidates of a routed trigger either.

It touches "What can it do?": a new target replaces the trigger's grant. The kind, the source and the declared inputs of a trigger stay fixed.

## What Changes

- An edit can give a trigger another agent, turn it into a routed trigger, or turn it back.
- A trigger's Configuration tab has a Target section with the fields of the wizard's step.
- The `triggers.update` tool of the platform MCP server takes the same fields.

## Impact

- `backend/internal/triggers`, `backend/internal/keelgatemcp`, `frontend/src/app/(dashboard)/triggers`
- ADR: Amendment 1 of `docs/adr/2026-12-23-trigger-routers-and-decision-providers.md`
