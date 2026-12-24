## Why

On a host with room for one sandbox, a trigger that fires soon after another fails. The first run has done its work but holds its memory until its idle timeout of 5 minutes. The second waits 3 minutes for an agent container, or 15 seconds for a sandbox, and fails.

It touches "How does it run?". Budgets, limits and what an agent may do stay the same.

## What Changes

- Under memory pressure, a trigger run that finished its work ends before its idle timeout.
- A run that waits for host memory stays queued.
- A sandbox that waits for host memory uses up no attempt, and the run says that it waits.

## Impact

- `backend/internal/agents`, `dockerruntime` and `sessionmanager`
- ADR: Amendment 6 of `docs/adr/2026-12-15-docker-runtime.md`
