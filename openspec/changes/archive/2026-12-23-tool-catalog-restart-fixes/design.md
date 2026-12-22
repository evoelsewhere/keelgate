# Design

## Decisions

### The rebuild is told which servers it knows nothing of

`Replace` gets the list of servers whose rows stay as they are: those in the registry that the introspector never reached. A snapshot has `Reached` for this. The delete excludes them, and nothing else changes: a server that answered with no tools loses its rows, and one that left the registry too.

The kept rows hold the time of their last discovery, so the page shows them as stale, as it does for an outage without a restart.

### No rebuild without a server list

The first cycle can run before the registry file was read. Its list of servers is then empty, which must not mean that there are none. The rebuild is skipped until `ServersAndLoaded` reports a read list. Take the list and the snapshots once for both the publish and the rebuild, or check that two reads cannot disagree in a way that deletes rows.

### Rejected

- Loading the rows into the introspector at the start. It would make them count as answers for the guard that removes scopes.
