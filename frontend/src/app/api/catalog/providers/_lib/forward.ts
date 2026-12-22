import 'server-only';
import { NextResponse, type NextRequest } from 'next/server';
import { getSession, isSessionValid } from '@keelgate/server/session';
import { forwardToGateway } from '@keelgate/server/catalog-gateway';

/** A test may take 15 seconds in the gateway, so the BFF waits longer than that. */
export const TEST_TIMEOUT_MS = 20_000;

interface ForwardOptions {
  method: 'GET' | 'POST' | 'PUT' | 'DELETE';
  /** The request whose JSON body goes to the gateway. */
  request?: NextRequest;
  timeoutMs?: number;
}

function refuse(status: number, code: string, message: string): NextResponse {
  return NextResponse.json({ code, message }, { status });
}

/**
 * Forwards one provider request to the gateway with the session token.
 *
 * Bodies can carry an API key. Nothing here logs a body or an error object, and
 * a failure answers with fixed text, so a key cannot reach a log or a response.
 */
export async function forwardProvider(
  path: string,
  { method, request, timeoutMs }: ForwardOptions,
): Promise<NextResponse> {
  const session = await getSession();
  if (!isSessionValid(session)) return refuse(401, 'unauthorized', 'No valid session');

  let body: string | undefined;
  if (request) {
    try {
      body = JSON.stringify(await request.json());
    } catch {
      return refuse(400, 'bad_request', 'Invalid JSON body');
    }
  }

  try {
    const upstream = await forwardToGateway(path, session.accessToken, {
      method,
      ...(body !== undefined && { body }),
      ...(timeoutMs !== undefined && { signal: AbortSignal.timeout(timeoutMs) }),
    });
    if (upstream.status === 204) return new NextResponse(null, { status: 204 });
    const responseBody = await upstream.json();
    const status = upstream.ok ? upstream.status : upstream.status >= 500 ? 502 : upstream.status;
    return NextResponse.json(responseBody, { status });
  } catch {
    return refuse(502, 'upstream_error', 'Failed to reach inference gateway');
  }
}

/**
 * The gateway path of one provider. `.` and `..` are refused: a URL resolves
 * them, which would turn this request into one for another catalog route.
 */
export async function forwardNamedProvider(
  name: string,
  suffix: '' | '/credential' | '/test',
  options: ForwardOptions,
): Promise<NextResponse> {
  if (name === '.' || name === '..') return refuse(404, 'not_found', 'Unknown provider');
  return forwardProvider(`/providers/${encodeURIComponent(name)}${suffix}`, options);
}
