# Design

## Context

`Driver.Reconcile` repairs leftovers at startup only. The scaler runs every 5 seconds and the reaper every minute. This change gives both a repair step.

## Decisions

### Sandboxes are swept from the database, by the reaper

One query returns the runs that ended or were deleted and still have a sandbox row that is not `lost`. The reaper calls `deleteRunSandbox` for each, which already records `agents.sandbox.deleted.v1`. The calls at the end of a run stay, because they remove the sandbox at once.

A check after the provisioning was rejected. It covers the race and not a failed removal, a crash between the two, or a caller that hung up.

`Driver.DeleteSandbox` changes in two ways. It removes the registry row when the container is gone, or the sweep would find the row again each minute. And it returns the error of a failed removal, which `removeWith` only logs today, so no deletion is recorded that did not happen.

A sandbox that is being created for an ended run is removed as well. The waiting `ProvisionSandbox` then fails, which is right.

### Draining rows are the list of open removals

`removeAsync` already sets a row to `draining` before it removes it. A new driver step, called at the start of each scaler pass, removes every `draining` row that no removal in this process works on. The driver keeps the ids of its running removals in memory for that. `Reconcile` keeps doing the same after a restart.

`removeNow` sets the row to `draining` too. A pool instance that failed to start then leaves the pool count even when its removal fails.

### The attachments are read from the control containers

The same step lists the tenant networks and inspects each control container once, whose networks and addresses the engine reports. It attaches the missing ones with `attachControl`. That is one list and two inspects per pass, whatever the number of tenants.

Attaching both to every network on each pass was rejected: it costs two calls per tenant every five seconds. Dropping the `nets` cache was rejected too, because a network that is in use is not launched on again for hours.
