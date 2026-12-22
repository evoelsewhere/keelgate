# Proposal

## Why

The portal's server keeps a person's session in a sealed cookie, renews it and calls the services for the browser. Four defects were proven with a test that fails today.

| # | Defect | Evidence |
| - | ------ | -------- |
| 1 | A name with accents is garbled. | The portal reads the name from the access token and takes each byte for one character. `Trần Thị Ánh` was stored as `Tráº§n Thá»‹ Ãnh`, and the sidebar and the chat show it that way. |
| 2 | Some requests fail when a tab wakes up. | After the access token expired, a page sends several requests at once. Each one renews the session with the same refresh token, and the identity service accepts it once. The other requests were sent to the sign-in page, although the session was renewed. |
| 3 | An API call without a session gets a web page. | The proxy answers it with a redirect to `/login`. The browser follows it and gets HTML with status 200, or 405 for a write. The pages expect a 401 and have a text for it, "Session expired. Sign in again.", which never shows. |
| 4 | An id can point to another endpoint. | Some routes put an id from the URL into the path of a service as it is. Deleting the trigger `../trigger-sources/src-1` called the delete of a trigger source. The person needs the right for it, so no access is gained, but a crafted link can start another action than the one it shows. |

The change touches **who is this agent**, for people: the portal shows and keeps the right identity.

## What Changes

- The name is read as UTF-8.
- Requests that renew the same session share one renewal.
- `/api/*` answers 401 in the usual error form when there is no session.
- Every id is encoded before it becomes a part of a service's path.

## Capabilities

### New Capabilities
- `portal-session`: how the portal keeps a person's session and calls the services with it.

### Modified Capabilities

None.

## Impact

- `frontend/src/proxy.ts`, `frontend/src/app/api/auth/session/route.ts`, `frontend/src/server/**`, and the routes under `frontend/src/app/api/agents`.
- Names in sessions from before the change stay garbled until the person signs in again.
- No page changes. The pages show their existing text for a 401.

## Out of Scope

- `frontend/src/app/(dashboard)/**/_services`, which belong to the pages.
- More than one portal container. The bundle runs one.
