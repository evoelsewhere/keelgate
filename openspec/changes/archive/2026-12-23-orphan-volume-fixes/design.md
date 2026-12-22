# Design

## Decisions

### The repair pass does what the start does, with a delay

At the start the driver removes every managed volume that no container mounts. The repair pass now does the same, but only for a volume it has seen unused for 30 minutes. A launch creates its volume before its container, so a volume without a container is normal for a short time. The longest launch is far below 30 minutes.

A sandbox takes up the volume name of its run again, so a leftover can be far older than 30 minutes when a launch needs it: a launch read-locks `volumeUse` from before it creates a volume until its container exists, and the pass only try-locks it, skips while a launch runs, and then holds it over its listings and removals, within one minute.

The driver keeps in memory when it first saw each volume unused. A volume that is mounted or gone is forgotten. After a restart the start handles the rest.

The pass lists the containers after the volumes. A container created between the two then counts, and a volume created after the listing is not looked at. A stopped container still mounts its volumes, so they are kept. When either listing fails, nothing is removed.

The pass runs often. It lists the volumes at most every 5 minutes.

### Rejected

- Keeping the row of the instance until its volume is gone. The row counts against the memory budget and the limits of the agent, and the container is gone.
- Storing the volume's name in the row. It solves one of the two cases and needs a migration.
