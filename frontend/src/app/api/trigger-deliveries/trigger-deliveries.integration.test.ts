/**
 * Integration tests for GET /api/trigger-deliveries: the route copies an explicit list of
 * filters to keelgate-triggers, so each filter needs a test that it is forwarded.
 */
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { http, HttpResponse } from 'msw';
import { NextRequest } from 'next/server';
import { server } from '@keelgate/test-utils';

vi.mock('@keelgate/server/config', () => ({
  config: { keelgateTriggersUrl: 'http://test-triggers-svc' },
}));

vi.mock('@keelgate/server/session', () => ({
  getSession: vi.fn(),
  isSessionValid: vi.fn().mockReturnValue(true),
}));

import { GET } from './route';
import { POST as redeliver } from './[id]/redeliver/route';
import { getSession } from '@keelgate/server/session';

beforeEach(() => {
  vi.mocked(getSession).mockResolvedValue({
    user: { sub: 'test-sub', email: 'test@keelgate.test', name: 'Test' },
    accessToken: 'test-access-token',
    refreshToken: 'test-refresh',
    expiresAt: Math.floor(Date.now() / 1000) + 3600,
    tenantId: 'test-tenant',
    permissions: { scopes: ['triggers:read'], evaluatedAt: 0 },
  } as never);
});

describe('POST /api/trigger-deliveries/[id]/redeliver', () => {
  it.each([
    ['one trigger', '{"trigger_id":"t2"}', { trigger_id: 't2' }],
    ['every trigger', undefined, {}],
  ])('replays the delivery for %s', async (_name, body, sent) => {
    let forwarded: unknown;
    server.use(
      http.post('http://test-triggers-svc/trigger-deliveries/d1/redeliver', async ({ request }) => {
        forwarded = await request.json();
        return HttpResponse.json({ delivery_id: 'd2', redelivery_of: 'd1' }, { status: 202 });
      }),
    );

    const res = await redeliver(
      new NextRequest('http://localhost/api/trigger-deliveries/d1/redeliver', {
        method: 'POST',
        body,
      }),
      { params: Promise.resolve({ id: 'd1' }) } as never,
    );

    expect(res.status).toBe(202);
    expect(forwarded).toEqual(sent);
  });
});

describe('GET /api/trigger-deliveries', () => {
  it('forwards the person filter and returns the page', async () => {
    let query: URLSearchParams | undefined;
    server.use(
      http.get('http://test-triggers-svc/trigger-deliveries', ({ request }) => {
        query = new URL(request.url).searchParams;
        return HttpResponse.json({ deliveries: [], next_cursor: '' });
      }),
    );

    const res = await GET(
      new NextRequest('http://localhost/api/trigger-deliveries?sender_user=me&status=failed'),
      { params: Promise.resolve({}) } as never,
    );

    expect(res.status).toBe(200);
    expect(query?.get('sender_user')).toBe('me');
    expect(query?.get('status')).toBe('failed');
  });
});
