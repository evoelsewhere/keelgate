/**
 * POST /api/auth/oidc-token?issuer=<Cloudflare Access issuer URL>
 *
 * Forwards the browser's PKCE code exchange to a Cloudflare Access token endpoint,
 * which sends no CORS headers. No session is required: this runs during sign-in.
 *
 * It holds no secret and grants nothing by itself. The code is single use and bound
 * to the PKCE verifier in the caller's browser, and identity verifies the ID token.
 * Only Cloudflare Access issuers and the fields of a code exchange are forwarded, so
 * the route cannot reach any other host.
 */
import 'server-only';

import { NextRequest, NextResponse } from 'next/server';

import { accessIssuerClientId } from '@keelgate/lib/access-issuer';

const FIELDS = ['code', 'code_verifier', 'redirect_uri'] as const;
const MAX_FIELD_LENGTH = 4096;
const NO_STORE = { 'Cache-Control': 'no-store' };

function fail(status: number, error: string): NextResponse {
  return NextResponse.json({ error }, { status, headers: NO_STORE });
}

export async function POST(request: NextRequest): Promise<NextResponse> {
  const issuer = request.nextUrl.searchParams.get('issuer') ?? '';
  const clientId = accessIssuerClientId(issuer);
  if (!clientId) return fail(400, 'invalid_request');

  const form = new URLSearchParams(await request.text());
  if (form.get('grant_type') !== 'authorization_code') return fail(400, 'unsupported_grant_type');
  if (form.get('client_id') !== clientId) return fail(400, 'invalid_client');

  const body = new URLSearchParams({ grant_type: 'authorization_code', client_id: clientId });
  for (const field of FIELDS) {
    const value = form.get(field);
    if (!value || value.length > MAX_FIELD_LENGTH) return fail(400, 'invalid_request');
    body.set(field, value);
  }

  try {
    const upstream = await fetch(`${issuer}/token`, {
      method: 'POST',
      body,
      headers: { Accept: 'application/json' },
      cache: 'no-store',
      redirect: 'manual',
      signal: AbortSignal.timeout(10_000),
    });
    // Access answers a bad code with a redirect when redirect_uri is set.
    if (upstream.status >= 300 && upstream.status < 400) return fail(400, 'invalid_grant');
    return NextResponse.json(await upstream.json(), { status: upstream.status, headers: NO_STORE });
  } catch (err) {
    console.error('[oidc-token] exchange failed', err instanceof Error ? err.name : 'unknown');
    return fail(502, 'server_error');
  }
}
