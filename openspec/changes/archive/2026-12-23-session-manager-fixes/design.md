# Design

## Context

`Registry` holds the sessions of an instance under one lock. Each session has a drain goroutine that reads the runner's events, reports them to keelgate-agents one after the other, and arms the idle timer. The runner's outbox has no limit, so a drain that waits loses nothing.

## Decisions

### 1. Start outside the lock

`Create` registers the session in a starting state under the lock, releases it, starts the runner, and then takes the lock again to finish. The starting state is a channel on the session that is closed when the start is over, like `handoff`.

- `Create` for a run that is starting waits for that start or its own context. It then answers `ErrSessionExists`, or starts the run itself when the first start failed. That is what the lock did.
- `lookupReady`, and `Interrupt` and `SendToolResult` with it, wait for the start in the same way.
- `Close` on a starting session cancels its context and waits for the start to give up. `startRecord` answers for a session that has started only.
- The callback routes find the session during its start, as today. The memory monitor and `CloseAll` must handle a session that is still starting.

The start gets one context with 5 minutes, which covers `initialize`, `session/new` or `session/load`, and the mode. The session's own context must not end with it.

### 2. Idempotent state reports on the server

`TransitionRunState` reads the run again after `ErrConflict`:

- The run already has the reported state: success, and nothing is recorded.
- The report ends the run, and the run is `active` or `idle`: the same transition from the state the run has. One more try is enough, since only the session itself moves a run between these two and a second conflict is an answer.
- Anything else stays a conflict.

This keeps the session-manager free of a second copy of the run's state. The rule for `idle` to `active` that is there today becomes the first case.

### 3. Repeat in the notifier

`HTTPNotifier` repeats state reports, summaries excluded, and the events for which `isDurableEvent` is true. It waits 250 ms, then twice as long each time, up to 5 seconds.

| Outcome | State report | Recorded event |
| ------- | ------------ | -------------- |
| Connection refused or no such host | repeat | repeat |
| 502, 503, 504 | repeat | repeat |
| 500, or a timeout after the request was sent | repeat | do not repeat, the row may exist |
| 4xx | do not repeat | do not repeat |

A state report can be repeated after a timeout because of decision 2. A second row for an event would show twice in the transcript, and an idempotency key would need a new column. This case is rare and is left as it is.

The 2 minutes belong to the outage and not to the call. The notifier remembers when the outage began and forgets it on the first answer. Without that, every event of a long outage would wait 2 minutes.

A call ends when its context ends. The final report uses a context without cancellation, so `CloseAll` gives it a limit of 10 seconds for each session: the engine kills the container after its stop timeout.

### 4. No resume after a close

`beginResume` returns false when `intentionalClose` or `cutByShutdown` is set. `Close` can also land after `beginResume`. The branch that abandons the resumed runner then reports the end of the run, from `idle`, with the result of `endedFailed`.

### 5. A message before the timer

A taken message must reach the drain. `wake` holds one entry and drops the next, so a queued rearm can hide a message. Messages get their own signal.

When the timer fires, the drain takes the registry lock and closes the session only when no message was taken since the timer was armed. It removes the session from the registry in the same step. `Send` counts the message under the read lock before it calls the runner, and undoes nothing when the runner fails: the timer is armed again. A `Send` that comes later finds no session.

## Risks

- A drain that waits for keelgate-agents delays the live view. The view is served by the same service, so it is away too.
- A stop or a close must not wait for a repeat. Both cancel the session's context, which ends the wait of an event. The final state report still goes out.
