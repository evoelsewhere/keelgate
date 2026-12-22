# Design

## Decisions

### The guard learns whether a turn was stopped

The code behind `Registry.Interrupt` reports whether a turn was in flight. The public method keeps its behavior: a stop with nothing to stop is no error. The guard sets its mark before the call, as today, and clears it when nothing was stopped. It records `loop_detected` after the call, and only for a stopped turn. The drain runs the guard, so the event of the stop still comes after the error.

### A session that cannot continue fails its run

`completeDrain` reports the session as idle first, since a resumed session may take a message right away. When no session takes over and none closed it, it now sets the failure of the session and reports the end, from the state `idle`. The kind is `start_failed`. The message says that the agent could not continue after the stop and that a new run is needed. It holds no internal text; the cause goes to the log.

A stop before the harness had a session takes the same path. There is nothing to resume, and the first message was not answered.

### Rejected

- Starting a fresh session under the same run. The agent would have lost the conversation, and the page would show it as if it had not.
