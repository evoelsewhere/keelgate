/** Integration tests for GET /api/usage/stats: one key's request count, with the caller's token. */
import { beforeEach, describe, expect, it, vi } from 'vitest';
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

import { GET } from './route';
import { getSession } from '@keelgate/server/session';

const call = (query: string) =>
  GET(new NextRequest(`http://localhost/api/usage/stats${query}`), {
    params: Promise.resolve({}),
  } as never);

const answer = (body: object, status = 200) =>
  server.use(
    http.get('http://test-gateway/usage/stats', ({ request }) =>
      request.headers.get('authorization') === 'Bearer test-access-token'
        ? HttpResponse.json(body, { status })
        : HttpResponse.json({}, { status: 401 }),
    ),
  );

describe('GET /api/usage/stats', () => {
  beforeEach(() => {
    vi.mocked(getSession).mockResolvedValue({
      accessToken: 'test-access-token',
      expiresAt: Math.floor(Date.now() / 1000) + 3600,
      tenantId: 'test-tenant',
    } as never);
  });

  it('counts the requests of the asked key only', async () => {
    answer({ data: [{ token_id: 'mine', request_count: 3, last_used: '2026-01-01T00:00:00Z' }] });
    await expect((await call('?token=mine')).json()).resolves.toEqual({ requests: 3 });
    await expect((await call('?token=other')).json()).resolves.toEqual({ requests: 0 });
  });

  it('refuses a call that names no key', async () => {
    expect((await call('')).status).toBe(400);
  });

  it('answers 502 when the gateway fails', async () => {
    answer({}, 500);
    expect((await call('?token=mine')).status).toBe(502);
  });
});
