/**
 * BFF route helpers — server-side only.
 *
 * Provides `withAuth`, a higher-order function that wraps a Next.js Route
 * Handler, performs the session validity check once, and forwards the
 * validated session to the inner handler. Use this instead of repeating the
 * manual `getSession()` + `isSessionValid()` guard in every BFF route.
 *
 * Usage:
 * ```ts
 * export const GET = withAuth(async (req, session) => {
 *   const result = await fetchWidgetsFromGateway(session.accessToken);
 *   // ...
 * });
 * ```
 */
import 'server-only';

import { type NextRequest, NextResponse } from 'next/server';
import { type IronSession } from 'iron-session';

import { getSession, isSessionValid } from '@keelgate/server/session';
import { UNAUTHORIZED_BODY, type SessionPayload } from '@keelgate/server/auth-config';
import { ApiError } from '@keelgate/server/api-error';

// ── Types ─────────────────────────────────────────────────────────────────────

/**
 * A BFF handler that has already been authenticated. The validated session is
 * passed as the second argument — `session.accessToken` is guaranteed to be
 * present and non-expired. The optional third argument forwards Next.js dynamic
 * segment params for routes like `[id]` and `[runId]`.
 */
export type AuthedHandler<TParams = Record<string, string>> = (
  req: NextRequest,
  session: IronSession<SessionPayload>,
  context?: { params: Promise<TParams> },
) => Promise<NextResponse>;

// ── Request bodies ────────────────────────────────────────────────────────────

/** Whether a parsed body is a JSON object. An array is not one here. */
export function isJsonObject(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value);
}

/**
 * Reads a request body that must be a JSON object. Anything else is the caller's
 * fault and throws a 400 `bad_request`, which `withAuth` turns into the answer.
 * With `optional`, an empty body reads as `{}`.
 */
export async function readJsonObject<T>(
  req: Request,
  { optional = false }: { optional?: boolean } = {},
): Promise<T> {
  const text = await req.text();
  if (optional && text === '') return {} as T;
  let body: unknown;
  try {
    body = JSON.parse(text);
  } catch {
    body = undefined;
  }
  if (!isJsonObject(body)) throw new ApiError(400, 'bad_request', 'Invalid JSON body');
  return body as T;
}

/** For answers that carry a file of a skill or plugin, which no cache may keep. */
export const NO_STORE = { headers: { 'Cache-Control': 'private, no-store' } };

// ── withAuth ──────────────────────────────────────────────────────────────────

/**
 * Wraps a BFF Route Handler with a session validity check.
 *
 * - Returns `401 { code: "unauthorized" }` if no valid session exists.
 * - Otherwise calls `handler(req, session, context)` with the validated session.
 * - An `ApiError` thrown by the handler (an upstream refusal surfaced by the
 *   typed server clients) becomes its own JSON response, code and status
 *   preserved. Handlers pass upstream verdicts through by not catching them.
 *   Of the upstream `details`, only a `missing_scopes` string list and the
 *   field, reason and scopes of a refused integration form reach the browser.
 *
 * The proxy (src/proxy.ts) already answers these: pages with a redirect to
 * /login, API calls with the same 401. This guard covers the routes the proxy
 * passes and a session that expired since.
 */
export function withAuth<TParams = Record<string, string>>(
  handler: AuthedHandler<TParams>,
): (req: NextRequest, context?: { params: Promise<TParams> }) => Promise<NextResponse> {
  return async (req: NextRequest, context?: { params: Promise<TParams> }) => {
    const session = await getSession();

    if (!isSessionValid(session)) {
      return NextResponse.json(UNAUTHORIZED_BODY, { status: 401 });
    }

    try {
      return await handler(req, session, context);
    } catch (err) {
      if (err instanceof ApiError) {
        const missing = missingScopes(err.details);
        const details = missing ? { missing_scopes: missing } : checkDetails(err);
        return NextResponse.json(
          {
            code: err.code,
            message: err.message,
            ...(details && { details }),
          },
          { status: err.status },
        );
      }
      throw err;
    }
  };
}

const isStringList = (value: unknown): value is string[] =>
  Array.isArray(value) && value.every((s) => typeof s === 'string');

/** Which value of an integration form was refused, and why: the console words it. */
function checkDetails({ code, details }: ApiError) {
  // Which values of a form were refused, by key.
  const fields = details?.fields;
  if (code === 'invalid_request' && isJsonObject(fields)) {
    return isStringList(Object.values(fields)) ? { fields } : undefined;
  }
  if (code !== 'integration_check_failed') return undefined;
  const { field, reason, scopes } = details ?? {};
  if (typeof field !== 'string' || typeof reason !== 'string') return undefined;
  return { field, reason, ...(isStringList(scopes) && { scopes }) };
}

/** The upstream's missing scopes when they are a list of strings, the one detail the browser needs. */
function missingScopes(details: Record<string, unknown> | undefined): string[] | undefined {
  const scopes = details?.missing_scopes;
  return isStringList(scopes) ? scopes : undefined;
}
