/**
 * POST /api/auth/logout
 *
 * Revokes the keelgate tokens server-side and destroys the session cookie.
 *
 * 1. Reads the session from the sealed cookie.
 * 2. Calls `POST /identity/revoke` for both the refresh token and access token
 *    (best-effort — we still destroy the local session even if revocation fails).
 * 3. Destroys the iron-session cookie.
 * 4. Answers 204. The caller opens /login: in the container `request.url` holds
 *    the bind address, so a redirect from here would lead away from the console.
 *
 * RFC 7009 §2.2: the revocation endpoint always returns HTTP 200, whether the
 * token was valid, already expired, or unknown. Both cases are treated as
 * success here so a stale or already-revoked token never blocks logout.
 */
import 'server-only';

import { revokeToken } from '@keelgate/server/revoke';
import { getSession } from '@keelgate/server/session';

export async function POST(): Promise<Response> {
  const session = await getSession();

  if (session.user) {
    // Fire revocation requests concurrently; don't block logout on failures.
    const [refreshResult, accessResult] = await Promise.allSettled([
      revokeToken(session.refreshToken, 'refresh_token'),
      revokeToken(session.accessToken, 'access_token'),
    ]);
    if (refreshResult.status === 'rejected') {
      console.error('[logout] refresh_token revocation failed:', refreshResult.reason);
    }
    if (accessResult.status === 'rejected') {
      console.error('[logout] access_token revocation failed:', accessResult.reason);
    }
  }

  // Destroy the local session cookie unconditionally.
  await session.destroy();

  return new Response(null, { status: 204 });
}
