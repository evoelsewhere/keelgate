import { http, HttpResponse } from 'msw';
import { NextRequest } from 'next/server';
import { describe, expect, it } from 'vitest';

import { server } from '@keelgate/test-utils';

import { POST } from './route';

const CLIENT = 'a'.repeat(64);
const ISSUER = `https://team.cloudflareaccess.com/cdn-cgi/access/sso/oidc/${CLIENT}`;
const VALID = {
  grant_type: 'authorization_code',
  client_id: CLIENT,
  code: 'the-code',
  code_verifier: 'the-verifier',
  redirect_uri: 'https://keelgate.example.com/auth/callback',
};

function post(fields: Record<string, string>, issuer = ISSUER): Promise<Response> {
  return POST(
    new NextRequest(`http://localhost/api/auth/oidc-token?issuer=${encodeURIComponent(issuer)}`, {
      method: 'POST',
      body: new URLSearchParams(fields).toString(),
      headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
    }),
  );
}

describe('POST /api/auth/oidc-token', () => {
  it('forwards only the fields of a code exchange and returns the reply', async () => {
    let sent = new URLSearchParams();
    server.use(
      http.post(`${ISSUER}/token`, async ({ request }) => {
        sent = new URLSearchParams(await request.text());
        return HttpResponse.json({ id_token: 'idt', token_type: 'Bearer' });
      }),
    );
    const res = await post({ ...VALID, extra: 'dropped' });
    expect(res.status).toBe(200);
    expect(res.headers.get('Cache-Control')).toBe('no-store');
    expect(await res.json()).toEqual({ id_token: 'idt', token_type: 'Bearer' });
    expect(Object.fromEntries(sent)).toEqual(VALID);
  });

  it.each([
    'https://evil.example.com',
    'http://169.254.169.254/latest',
    `https://team.cloudflareaccess.com.evil.example/cdn-cgi/access/sso/oidc/${CLIENT}`,
    `https://user@team.cloudflareaccess.com/cdn-cgi/access/sso/oidc/${CLIENT}`,
    `${ISSUER}/../x`,
    '',
  ])('refuses the issuer %s', async (issuer) => {
    expect((await post(VALID, issuer)).status).toBe(400);
  });

  it.each([
    { ...VALID, grant_type: 'client_credentials' },
    { ...VALID, client_id: 'b'.repeat(64) },
    { ...VALID, code_verifier: '' },
    { ...VALID, code: 'x'.repeat(5000) },
  ])('refuses a request that is not this client’s code exchange', async (fields) => {
    expect((await post(fields)).status).toBe(400);
  });

  it('reports a redirect from the provider as a rejected code', async () => {
    server.use(
      http.post(`${ISSUER}/token`, () => HttpResponse.redirect(`${VALID.redirect_uri}?error=x`)),
    );
    const res = await post(VALID);
    expect(res.status).toBe(400);
    expect(await res.json()).toEqual({ error: 'invalid_grant' });
  });

  it('answers 502 when the provider cannot be reached', async () => {
    server.use(http.post(`${ISSUER}/token`, () => HttpResponse.error()));
    expect((await post(VALID)).status).toBe(502);
  });
});
