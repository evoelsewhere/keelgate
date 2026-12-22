# Design

## Context

`HandleEvent` already stores an event delivery and its fan-out in one transaction, with a savepoint for each trigger. The webhook and schedule paths predate it. This change brings them to the same shape.

## Decisions

### Ingest works in three steps

1. **Prepare, outside a transaction.** Read the source's triggers, match them, and ask identity for the sender and the link keys. These are HTTP calls with their own timeouts, so they must not hold a database transaction. An error reading the triggers is returned.
2. **Store, in one transaction.** Insert the delivery with its resolved sender, then the filtered outcomes, then admit each match in a savepoint of its own, and derive the status when nothing was queued. An error of the transaction is returned, and the handler answers 500.
3. **After the commit.** Count the accepted request and store the feedback origin. Both stay best effort.

`fanOut` splits into a prepare part that returns the matches and their fields, and a store part. Ingest, the repeat path and the webhook replay share both.

A savepoint per trigger, as in `fanOutEvent`: a fault of one fire costs that trigger a `dropped` outcome, and a lost connection fails the commit, which fails the whole delivery.

### A repeat is recognized before the identity calls

A repeat keeps the sender of the original and is not looked up again. So ingest first reads the delivery by its provider id. When there is one, it takes the repeat path. The insert's conflict stays the authority for two arrivals at once: the loser takes the repeat path after its transaction ends.

An error on the repeat path is returned as well. Today it is logged and the sender gets 200.

### The tick uses the same transaction

`TickScheduled` inserts the delivery and admits the fire in one transaction. An infrastructure error rolls both back. The minute then has no delivery, and the next pass treats it as any missed minute. No new retry is needed.

### Trigger locks are taken in id order

Admission locks the trigger row. One transaction now locks several, so both list queries, for a source and for an event type, order by id. Two deliveries of one source then cannot deadlock.

### An unreadable trigger leaves the claim

`DispatchPending` reports the fire as kept, as it does for a held one, and the worker does not release it. The stale-claim sweep returns it to the queue after 15 minutes. Returning it at once was rejected: `HoldPending` spends the holds a fire has for a starting run, and it needs the same database that just failed.

### Missed minutes start after the last change

The lower bound is the later of one hour ago and the first whole minute after `updated_at`. Every edit moves `updated_at`, a rename included. A rename in the first minute after downtime can therefore hide a missed minute. Tracking schedule changes in a column of their own is not worth that case.

A pass reconciles first and then fires the current minute, in the same goroutine. With `replace`, the default of a schedule, the newest fire is then the one that stays. A failed reconcile does not stop the current minute.

### NUL is removed where the queue row is built

`Admission.Admit` cleans the values of `fields` with `cleanText` before it renders a key or stores them, so every kind of trigger and every column is covered once.

### Replays are the rows with `fired_by`

A replay stores who asked for it. A sender's repeat has no `fired_by`. `CountRedeliveries` counts the first kind only.
