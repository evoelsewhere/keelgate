# Design

## Decisions

### The position is sent as an SSE message with only an id

`stream` in `keelgateevents` writes `id: <position>` and an empty line before anything else when the caller named no position. A browser and every SSE reader that follows the standard keep the id and hand no event to the page. Position 0 is an empty log, and a resume from 0 then reads everything after it, which is right.

The typed client tells its caller each id that comes without data, through an optional function in `Query`. The trigger consumer names its position itself and needs no change.

### The run feed knows whether it has a position

The feed keeps the position together with a flag for whether it has one. 0 is a valid position. Only a feed without a position opens live.

### The run list stream sends the tenant's position

`GET /api/v1/runs/stream` sends `id: <position>` with the position `subscribe` returned. When the feed has handled no event of the tenant, this is 0, and a resume from 0 is already answered with `reset`: the client loads its page again. This costs one reload on a quiet tenant and loses nothing. A stream that resumes sends no extra id, as the client has one.

### Rejected

- Sending the id with every heartbeat. It moves the position of filtered streams along, but it also writes to every open stream for no event.
