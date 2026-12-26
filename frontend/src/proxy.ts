/**
 * Next.js Edge Middleware — authentication guard.
 *
 * Runs on every request matched by `config.matcher` (all routes except static
 * assets). For each request it:
 *
 *   1. Skips public paths (login page, BFF auth routes).
 *   2. Reads and unseals the iron-session cookie (Web Crypto API — Edge safe).
 *   3. Without a valid session, answers /api/* with 401 and leads a page to
 *      /login?next=<path>. A path that checks the session itself is passed on,
 *      and answers in its own words.
 *   4. Attempts an inline token refresh when the access token expires within
 *      5 minutes, writing the updated session back to the response cookie.
 *      Requests that carry the same refresh token share one renewal. If it fails
 *      for an expired token, the request is answered as in 3.
 *
 * IMPORTANT: Do NOT import `server-only` here — Edge Runtime does not run
 * Node.js built-ins. `iron-session` v8 uses the Web Crypto API exclusively.
 */
import { getIronSession } from 'iron-session';
import { type NextRequest, NextResponse } from 'next/server';

import {
  getSessionOptions,
  refreshExpiresAt,
  tenantIdFromAccessToken,
  SESSION_COOKIE_NAME,
  UNAUTHORIZED_BODY,
  type SessionPayload,
  type BackendSessionResponse,
} from '@keelgate/server/auth-config';
import {
  APP_ROUTES,
  PUBLIC_PATHS,
  SELF_CHECKED_SESSION_PATHS,
  isSafeRedirectPath,
} from '@keelgate/lib/routing';
import {
  THEME_OVERRIDE_HEADER,
  THEME_PARAM,
  wantsDefaultTheme,
} from '@keelgate/lib/theme-override';

// ── Inline refresh ────────────────────────────────────────────────────────────

/**
 * Attempts a best-effort inline token refresh against the Go identity service.
 * Returns the updated token data on success, or `null` on any failure.
 *
 * `process.env.KEELGATE_API_URL` is available in Edge Runtime — it is a
 * server-side env var read at request time, not baked in at build time.
 */
async function tryRefresh(
  refreshToken: string,
  tenantId: string,
): Promise<BackendSessionResponse | null> {
  const apiBase = process.env.KEELGATE_API_URL?.replace(/\/$/, '');
  if (!apiBase) return null;

  try {
    const response = await fetch(`${apiBase}/identity/session`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
      body: JSON.stringify({
        grant_type: 'refresh_token',
        refresh_token: refreshToken,
        tenant_id: tenantId,
      }),
      cache: 'no-store',
      signal: AbortSignal.timeout(5_000),
    });

    if (!response.ok) return null;
    return (await response.json()) as BackendSessionResponse;
  } catch {
    return null;
  }
}

// ── Shared renewal ────────────────────────────────────────────────────────────

/** A renewal answers late requests with the old cookie for this long. */
const RENEWAL_KEPT_MS = 60_000;

interface Renewal {
  result: Promise<BackendSessionResponse | null>;
  /** Set once the renewal succeeded. A pending one is kept. */
  until?: number;
}

// By the hash of the refresh token. The identity service accepts a refresh token once, and a page
// that wakes up sends several requests with the same one. One portal process runs.
const renewals = new Map<string, Renewal>();

async function renew(
  refreshToken: string,
  tenantId: string,
): Promise<BackendSessionResponse | null> {
  const digest = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(refreshToken));
  const key = Array.from(new Uint8Array(digest), (b) => b.toString(16).padStart(2, '0')).join('');

  // No await from here to the set, so that only the first request starts a renewal.
  const now = Date.now();
  for (const [other, { until }] of renewals) {
    if (until !== undefined && until <= now) renewals.delete(other);
  }
  const running = renewals.get(key);
  if (running) return running.result;

  const renewal: Renewal = { result: tryRefresh(refreshToken, tenantId) };
  renewals.set(key, renewal);
  const result = await renewal.result;
  // A failed one is removed at once, so the next request tries again.
  if (result) renewal.until = Date.now() + RENEWAL_KEPT_MS;
  else renewals.delete(key);
  return result;
}

// ── No session ────────────────────────────────────────────────────────────────

/**
 * Answers a request that has no valid session. An API call gets 401: a redirect
 * would hand the page's fetch the HTML of the sign-in page. A page is led to
 * sign-in and back.
 */
function withoutSession(request: NextRequest): NextResponse {
  const { pathname } = request.nextUrl;
  if (pathname.startsWith('/api/')) {
    return NextResponse.json(UNAUTHORIZED_BODY, { status: 401 });
  }
  const loginUrl = new URL(APP_ROUTES.login, request.url);
  // GitHub's return is worth nothing without its query, so that page keeps it through sign-in.
  let next =
    pathname === APP_ROUTES.integrations.githubCreated
      ? `${pathname}${request.nextUrl.search}`
      : pathname;
  // A theme that cannot be read is repaired with the default one, sign-in included.
  if (wantsDefaultTheme(request.nextUrl.searchParams)) {
    loginUrl.searchParams.set(THEME_PARAM, 'default');
    next = `${pathname}?${THEME_PARAM}=default`;
  }
  if (isSafeRedirectPath(next)) {
    loginUrl.searchParams.set('next', next);
  }
  return NextResponse.redirect(loginUrl);
}

// ── Passing on ───────────────────────────────────────────────────────────────

/** The request headers the page sees, when they differ from the browser's. */
function pageHeaders(request: NextRequest): Headers | undefined {
  if (!wantsDefaultTheme(request.nextUrl.searchParams)) return undefined;
  const headers = new Headers(request.headers);
  headers.set(THEME_OVERRIDE_HEADER, 'default');
  return headers;
}

function passOn(headers: Headers | undefined): NextResponse {
  return headers ? NextResponse.next({ request: { headers } }) : NextResponse.next();
}

// ── Proxy ────────────────────────────────────────────────────────────────

export async function proxy(request: NextRequest): Promise<NextResponse> {
  const { pathname } = request.nextUrl;

  // 1. Skip public paths — no session check required.
  const forwarded = pageHeaders(request);
  if (PUBLIC_PATHS.has(pathname)) {
    return passOn(forwarded);
  }
  // These check the session themselves, so there is no redirect from here — but
  // the token is renewed on them as anywhere else.
  const checksItself = SELF_CHECKED_SESSION_PATHS.has(pathname);

  // 2. Read and unseal the session cookie.
  const response = passOn(forwarded);
  const sessionOptions = getSessionOptions();

  const session = await getIronSession<SessionPayload>(request, response, sessionOptions);

  // 3. No valid session.
  if (!session.user || !session.accessToken) {
    return checksItself ? response : withoutSession(request);
  }

  // 4. Inline refresh when the token expires within 5 minutes.
  const nowSeconds = Math.floor(Date.now() / 1000);
  const secondsUntilExpiry = session.expiresAt - nowSeconds;

  if (secondsUntilExpiry < 5 * 60) {
    const refreshed = await renew(session.refreshToken, session.tenantId);

    if (!refreshed) {
      // Only destroy the session if the token is truly expired. When the
      // backend is transiently unavailable within the 5-minute warning window,
      // the token is still valid — fall through and let the request proceed
      // rather than logging the user out for a transient failure.
      if (secondsUntilExpiry <= 0) {
        await session.destroy();
        const ended = checksItself ? response : withoutSession(request);
        // iron-session appends to the raw header, which response.cookies does not see.
        const cleared = response.headers.get('set-cookie');
        if (cleared) ended.headers.set('set-cookie', cleared);
        return ended;
      }
      // Token still valid — pass through with stale data; refresh will be
      // retried on the next request.
      return response;
    }

    // Re-bind iron-session with options derived from the refreshed token TTL so
    // the cookie maxAge stays in sync with the new refresh token's expiry.
    // iron-session bakes maxAge at getIronSession() time, not at save() time,
    // so we must create a new session instance to pick up the updated value.
    const refreshedSession = await getIronSession<SessionPayload>(
      request,
      response,
      getSessionOptions(refreshed.refresh_token_expires_in),
    );
    refreshedSession.user = session.user;
    refreshedSession.tenantId = tenantIdFromAccessToken(refreshed.access_token) ?? session.tenantId;
    refreshedSession.apiAuthoring = refreshed.api_authoring ?? true;
    refreshedSession.accessToken = refreshed.access_token;
    refreshedSession.refreshToken = refreshed.refresh_token;
    refreshedSession.expiresAt = refreshed.issued_at + refreshed.expires_in;
    refreshedSession.refreshExpiresAt = refreshExpiresAt(
      refreshed.issued_at,
      refreshed.refresh_token_expires_in,
    );

    await refreshedSession.save();

    // Forward the refreshed session cookie to downstream Server Components and
    // Route Handlers. Middleware writes to response.headers (→ Set-Cookie for
    // the browser) but cookies() from next/headers reads from the *request*
    // side. Without this, Server Components in the same render cycle still see
    // the expired token.
    //
    // iron-session writes via response.headers.append("set-cookie", ...) which
    // does NOT update response.cookies internal state — parse the raw header.
    let refreshedCookieValue: string | undefined;
    const setCookieHeader = response.headers.get('set-cookie') ?? '';
    const cookieMatch = setCookieHeader.match(
      new RegExp(`(?:^|,\\s*)${SESSION_COOKIE_NAME}=([^;,]+)`),
    );
    if (cookieMatch) {
      refreshedCookieValue = cookieMatch[1];
    }

    if (refreshedCookieValue) {
      const existingCookieHeader = request.headers.get('cookie') ?? '';
      const updatedCookieHeader = [
        ...existingCookieHeader
          .split(';')
          .map((c) => c.trim())
          .filter((c) => c && !c.startsWith(`${SESSION_COOKIE_NAME}=`)),
        `${SESSION_COOKIE_NAME}=${refreshedCookieValue}`,
      ].join('; ');

      const requestHeaders = new Headers(forwarded ?? request.headers);
      requestHeaders.set('cookie', updatedCookieHeader);

      const forwardedResponse = NextResponse.next({ request: { headers: requestHeaders } });
      // Copy the Set-Cookie from the original response so the browser also
      // receives the refreshed cookie.
      const responseSetCookie = response.headers.get('set-cookie');
      if (responseSetCookie) {
        forwardedResponse.headers.set('set-cookie', responseSetCookie);
      }
      return forwardedResponse;
    }
  }

  return response;
}

// ── Matcher ───────────────────────────────────────────────────────────────────

/**
 * Run the middleware on all routes except Next.js internals and static files.
 * The auth API routes are in PUBLIC_PATHS and are skipped inside the function.
 */
export const config = {
  matcher: [
    /*
     * Match all request paths except:
     *   - _next/static  (static files)
     *   - _next/image   (image optimisation)
     *   - favicon.ico
     *   - Any file in the public/ directory (has a dot extension)
     *   - theme-assets/ (the logo and fonts of the sign-in page)
     *   - api/skills/uploads, whose body the proxy would hold in memory and cut at 10 MB
     */
    '/((?!_next/static|_next/image|favicon\\.ico|theme-assets/|api/skills/uploads$|.*\\.(?:svg|png|jpg|jpeg|gif|webp|ico|css|js)$).*)',
  ],
};
