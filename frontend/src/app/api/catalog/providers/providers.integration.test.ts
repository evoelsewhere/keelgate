/**
 * Integration tests for the provider BFF routes. MSW stands in for the
 * inference gateway and the session is mocked. A marker key follows each body.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { http, HttpResponse } from 'msw';
import { NextRequest } from 'next/server';
import { server } from '@keelgate/test-utils';

vi.mock('@keelgate/server/config', () => ({
  config: { inferenceGatewayUrl: 'http://test-gateway' },
}));

vi.mock('@keelgate/server/session', () => ({
  getSession: vi.fn(),
  isSessionValid: vi.fn().mockReturnValue(true),
}));

import { GET, POST } from './route';
import { DELETE, PUT } from './[name]/route';
import { PUT as PUT_KEY } from './[name]/credential/route';
import { POST as TEST_SAVED } from './[name]/test/route';
import { POST as TEST_NEW } from '../provider-test/route';
import { getSession, isSessionValid } from '@keelgate/server/session';

const KEY = 'marker-marker-marker';

const request = (method: string, body?: unknown) =>
  new NextRequest('http://localhost/api/catalog/providers', {
    method,
    ...(body !== undefined && { body: JSON.stringify(body) }),
  });
const named = (name: string) => ({ params: Promise.resolve({ name }) });

describe('provider BFF routes', () => {
  const consoleSpies: ReturnType<typeof vi.spyOn>[] = [];

  beforeEach(() => {
    vi.mocked(getSession).mockResolvedValue({ accessToken: 'token' } as never);
    vi.mocked(isSessionValid).mockReturnValue(true);
    for (const method of ['log', 'info', 'warn', 'error', 'debug'] as const) {
      consoleSpies.push(vi.spyOn(console, method).mockImplementation(() => {}));
    }
  });

  afterEach(() => {
    // Nothing a route handles may reach a log.
    for (const spy of consoleSpies.splice(0)) {
      expect(JSON.stringify(spy.mock.calls)).not.toContain(KEY);
      spy.mockRestore();
    }
  });

  it('lists providers with the authoring switch', async () => {
    server.use(
      http.get('http://test-gateway/catalog/providers', () =>
        HttpResponse.json({ data: [], api_authoring: true }),
      ),
    );
    const res = await GET();
    expect(await res.json()).toEqual({ data: [], api_authoring: true });
  });

  it('forwards the key of a new provider with the session token', async () => {
    let received: unknown;
    let auth: string | null = null;
    server.use(
      http.post('http://test-gateway/catalog/providers', async ({ request: req }) => {
        received = await req.json();
        auth = req.headers.get('authorization');
        return HttpResponse.json({ data: { name: 'compatible:anthropic' } }, { status: 201 });
      }),
    );
    const res = await POST(request('POST', { name: 'anthropic', api_key: KEY }));
    expect(res.status).toBe(201);
    expect(received).toEqual({ name: 'anthropic', api_key: KEY });
    expect(auth).toBe('Bearer token');
    expect(await res.text()).not.toContain(KEY);
  });

  it('forwards update, credential, both tests and delete to their routes', async () => {
    const seen: string[] = [];
    const record = async ({ request: req }: { request: Request }) => {
      seen.push(`${req.method} ${new URL(req.url).pathname}`);
      return req.method === 'DELETE'
        ? new HttpResponse(null, { status: 204 })
        : HttpResponse.json({ data: { result: 'ok' } });
    };
    server.use(http.all('http://test-gateway/catalog/*', record));
    await PUT(request('PUT', { version: 1 }), named('open router'));
    await PUT_KEY(request('PUT', { api_key: KEY }), named('anthropic'));
    await TEST_SAVED(request('POST', { api_key: KEY }), named('anthropic'));
    await TEST_NEW(request('POST', { preset: 'openai', api_key: KEY }));
    const deleted = await DELETE(request('DELETE'), named('anthropic'));
    expect(deleted.status).toBe(204);
    expect(seen).toEqual([
      'PUT /catalog/providers/open%20router',
      'PUT /catalog/providers/anthropic/credential',
      'POST /catalog/providers/anthropic/test',
      'POST /catalog/providers/test',
      'DELETE /catalog/providers/anthropic',
    ]);
  });

  it('refuses a name a URL would resolve to another route', async () => {
    const res = await DELETE(request('DELETE'), named('..'));
    expect(res.status).toBe(404);
  });

  it('keeps the refusal details and turns a server error into 502', async () => {
    server.use(
      http.delete('http://test-gateway/catalog/providers/a', () =>
        HttpResponse.json(
          { code: 'provider_in_use', details: { virtual_models: ['a/b'] } },
          { status: 409 },
        ),
      ),
      http.put('http://test-gateway/catalog/providers/a/credential', () =>
        HttpResponse.json({ code: 'internal_error' }, { status: 500 }),
      ),
    );
    const refused = await DELETE(request('DELETE'), named('a'));
    expect(refused.status).toBe(409);
    expect((await refused.json()).details.virtual_models).toEqual(['a/b']);
    const failed = await PUT_KEY(request('PUT', { api_key: KEY }), named('a'));
    expect(failed.status).toBe(502);
  });

  it('answers with fixed text when the gateway is not reached or the body is not JSON', async () => {
    server.use(http.post('http://test-gateway/catalog/providers', () => HttpResponse.error()));
    const unreached = await POST(request('POST', { api_key: KEY }));
    expect(unreached.status).toBe(502);
    expect(await unreached.text()).not.toContain(KEY);

    const invalid = await POST(
      new NextRequest('http://localhost/api/catalog/providers', {
        method: 'POST',
        body: `{"api_key":"${KEY}"`,
      }),
    );
    expect(invalid.status).toBe(400);
    expect(await invalid.text()).not.toContain(KEY);
  });

  it('refuses without a session', async () => {
    vi.mocked(isSessionValid).mockReturnValue(false);
    const res = await POST(request('POST', { api_key: KEY }));
    expect(res.status).toBe(401);
  });
});
