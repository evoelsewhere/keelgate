# Design

## Context

The run list stream (`run_stream.go`) already closes a slow subscriber, sends a heartbeat, checks revocation and ends at a deadline. This change gives the event stream of one run the same behavior with the same helpers and settings.

## Decisions

### A full buffer closes the subscriber for a recorded event only

`Publish` holds a write lock. For a subscriber whose buffer is full:
- an event with a sequence number removes the subscriber and closes its channel;
- an event without one is dropped, as today.

The handler still drains what the channel holds, then returns. `cancel` can run after the hub closed the channel, so removal must be safe to repeat. The buffer grows from 64 to 256, the size the run list stream uses.

Closing for a lost text piece was rejected. A reconnect costs more than a gap that the recorded paragraph fills moments later.

### `text_block` goes to live streams

Today the hub withholds it, and the page cannot repair a paragraph with a gap. Sent live, it is the truth for the text before a tool call, and `message_complete` is the truth for the text after the last one. The page replaces the streamed text of the paragraph with it. `replayOnlyEventTypes` and its uses go away.

The page can be changed first: replacing works with a hub that withholds `text_block` too. Sending it live before the page can replace it would show every paragraph twice. So the page's change is committed first or with this one.

### Recorded text keeps its place behind its pieces

The session-manager also sends a `text_block` when a message arrives in the middle of a paragraph. It sends that one from the request, while its event loop may still hold pieces of the same text. Live, the page would then show the late pieces after the recorded text. So the request hands the text to the event loop, behind the queued events, and waits until it is sent. The message follows. The wait ends with the request's context.

### One recorded event at a time per run

A lock per run covers storing an event and sending it to the open streams, wherever keelgate-agents does both. One lock for all runs was rejected: a slow write for one run would hold up every other. A lock that no caller holds or waits for is removed, so ended runs leave nothing behind.

### Lifetime

The handler wraps its context with `streamDeadline` and checks `mw.RevokedSince` on each heartbeat, exactly as `handleStreamRuns` does. It writes `retry: 1000` and `: open` first, so a browser reports the connection as open before the first event and reconnects after one second instead of its own default of about three.

The browser reconnects by itself with `Last-Event-ID`. The BFF route reads the session on each connection, so the new stream carries the refreshed token.

### The type is checked at the push handler

The handler is the only way in for a type that keelgate-agents did not choose. A fixed list was rejected: the ADR lets the session-manager add streamed types without a release of keelgate-agents.
