# Design

## Decisions

### One renewal per refresh token

`proxy.ts` keeps a map from the hash of a refresh token to the promise of its renewal. A request that finds an entry waits for it and stores the same new session in its own cookie. An entry of a successful renewal stays for 60 seconds, because a request that left the browser before the new cookie arrived still carries the old one. A failed renewal is removed at once, so the next request tries again.

The map holds tokens in the memory of the process that already unseals them. It is bounded by the 60 seconds.

Accepting an old refresh token again for a while in the identity service was rejected. A stolen token would then work beside the real one.

### 401 for the API

The proxy answers `/api/*` with `{ code: "unauthorized", message }` and 401, in both places where it redirects today. `withAuth` uses the same body. `/api/integration-links/callback` is opened by the browser as a page and handles a missing session itself, so it passes the proxy without one. Check the public paths for others like it.

### The name

One helper decodes the payload of a token from base64url as UTF-8. The session route and `tenantIdFromAccessToken` both use it. It must work in the proxy's runtime.

### Encoding

`encodeURIComponent` on each id, and a refusal of an empty id, `.` and `..`, which the URL parser resolves even when they are encoded. `skills-client.ts` has such a `segment` helper. Move it to a shared place and use it in every client.
