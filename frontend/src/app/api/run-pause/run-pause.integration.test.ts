/** Integration tests for /api/run-pause. MSW stands in for identity. */
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { http, HttpResponse } from 'msw';
import { NextRequest } from 'next/server';
import { server } from '@keelgate/test-utils';

vi.mock('@keelgate/server/config', () => ({ config: { keelgateApiUrl: 'http://test-identity' } }));

vi.mock('@keelgate/server/session', () => ({
  getSession: vi.fn(),
  isSessionValid: vi.fn().mockReturnValue(true),
}));

import { DELETE, GET, PUT } from './route';
import { getSession } from '@keelgate/server/session';

const STATUS = 'http://test-identity/identity/run-pause';
const SETTING = 'http://test-identity/identity/platform-settings/run-pause';
const PAUSE = { paused: true, reason: 'Deployment', ends_at: '2026-12-25T16:30:00Z' };
const request = (query = '', init?: { method: string; body?: string }) =>
  new NextRequest(`http://localhost/api/run-pause${query}`, init);

describe('/api/run-pause', () => {
  beforeEach(() => {
    vi.mocked(getSession).mockResolvedValue({
      accessToken: 'test-access-token',
      tenantId: 'test-tenant',
    } as never);
    server.use(http.get(STATUS, () => HttpResponse.json(PAUSE)));
  });

  it('reads the pause without the count unless it is asked for', async () => {
    const counted = vi.fn(() => HttpResponse.json({ ...PAUSE, runs_at_work: 2 }));
    server.use(http.get(SETTING, counted));
    expect(await (await GET(request())).json()).toEqual({ data: PAUSE });
    expect(counted).not.toHaveBeenCalled();
    expect(await (await GET(request('?at_work=1'))).json()).toEqual({
      data: { ...PAUSE, runs_at_work: 2 },
    });
  });

  it('still shows the pause to who may not see the count', async () => {
    server.use(
      http.get(SETTING, () =>
        HttpResponse.json({ code: 'not_platform_tenant', message: 'no' }, { status: 403 }),
      ),
    );
    const res = await GET(request('?at_work=1'));
    expect(res.status).toBe(200);
    expect(await res.json()).toEqual({ data: PAUSE });
  });

  it('pauses and ends with the token of the person, and passes a refusal on', async () => {
    const seen: unknown[] = [];
    server.use(
      http.put(SETTING, async ({ request: r }) => {
        seen.push(r.headers.get('Authorization'), await r.json());
        return HttpResponse.json(PAUSE);
      }),
      http.delete(SETTING, () =>
        HttpResponse.json({ code: 'forbidden', message: 'only a person' }, { status: 403 }),
      ),
    );
    const body = JSON.stringify({ reason: 'Deployment', minutes: 60, extra: true });
    expect((await PUT(request('', { method: 'PUT', body }))).status).toBe(200);
    expect(seen).toEqual(['Bearer test-access-token', { reason: 'Deployment', minutes: 60 }]);
    expect((await DELETE(request('', { method: 'DELETE' }))).status).toBe(403);
  });
});
