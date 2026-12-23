# Proposal

## Why

Volumes of ended runs stay on the disk until `keelgate-agents` restarts. Two ways were proven with tests:

- The engine refuses to remove a volume. The driver writes a log line and deletes the instance's row, so nothing tries again.
- A session-manager container is already gone when its instance is removed. The name of its volume comes from the container, so the volume is skipped.

The files of the runs stay readable on the host for that time, and the disk fills up.

The change does not touch identity, access or credentials.

## What Changes

- The repair pass also removes managed volumes that no container has used for 30 minutes.

## Capabilities

### New Capabilities

None.

### Modified Capabilities
- `runtime-instances`: leftover volumes are removed while the service runs.

## Impact

- `backend/internal/agents/dockerruntime`.
