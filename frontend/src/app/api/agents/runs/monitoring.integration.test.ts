/** Integration tests for the BFF routes behind the monitoring widgets. MSW stands in for the services. */
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { http, HttpResponse } from 'msw';
import { NextRequest } from 'next/server';
import { server } from '@keelgate/test-utils';

vi.mock('@keelgate/server/config', () => ({
  config: {
    keelgateAgentsUrl: 'http://test-agents',
    keelgateApiUrl: 'http://test-identity',
    inferenceGatewayUrl: 'http://test-gateway/v1',
  },
}));
vi.mock('@keelgate/server/session', () => ({
  getSession: vi.fn(),
  isSessionValid: vi.fn().mockReturnValue(true),
}));

import { getSession } from '@keelgate/server/session';
import { GET as activity } from './activity/route';
import { GET as failures } from './failures/route';
import { GET as modelHealth } from '../../analytics/model-health/route';
import { GET as platformHealth } from '../../platform-health/route';
import { GET as capacity } from '../../runtime-capacity/route';

beforeEach(() => {
  vi.mocked(getSession).mockResolvedValue({
    accessToken: 'test-access-token',
    tenantId: 'test-tenant',
  } as never);
});

const get = (query = '', cookie?: string) =>
  new NextRequest(`http://localhost/api/x${query}`, { ...(cookie && { headers: { cookie } }) });

const WITH_PERIOD = [
  ['activity', activity, 'http://test-agents/api/v1/runs/activity'],
  ['failures', failures, 'http://test-agents/api/v1/runs/failures'],
  ['model health', modelHealth, 'http://test-gateway/v1/analytics/model-health'],
] as const;
const ALL = [
  ...WITH_PERIOD,
  ['capacity', capacity, 'http://test-agents/api/v1/runtime-capacity'],
  [
    'platform health',
    platformHealth,
    'http://test-identity/identity/platform-settings/service-health',
  ],
] as const;

describe('monitoring routes', () => {
  it.each(ALL)('%s passes the answer and the token on', async (_, route, upstream) => {
    const tokens: (string | null)[] = [];
    server.use(
      http.get(upstream, ({ request }) => {
        tokens.push(request.headers.get('Authorization'));
        return HttpResponse.json({ figure: 1 });
      }),
    );
    const res = await route(get(), undefined as never);
    expect([res.status, await res.json()]).toEqual([200, { data: { figure: 1 } }]);
    expect(tokens).toEqual(['Bearer test-access-token']);
  });

  it.each(ALL)('%s passes a refusal on', async (_, route, upstream) => {
    server.use(http.get(upstream, () => HttpResponse.json({ code: 'forbidden' }, { status: 403 })));
    expect((await route(get(), undefined as never)).status).toBe(403);
  });

  it.each(WITH_PERIOD)('%s takes a period and the time zone', async (_, route, upstream) => {
    const asked: string[] = [];
    server.use(
      http.get(upstream, ({ request }) => {
        asked.push(new URL(request.url).search);
        return HttpResponse.json({});
      }),
    );
    await route(get(), undefined as never);
    await route(get('?period=30d', 'keelgate_time_zone=Asia/Tokyo'), undefined as never);
    expect(asked[0]).toBe('?period=7d');
    expect(asked[1]).toBe('?period=30d&time_zone=Asia%2FTokyo');
    expect((await route(get('?period=1y'), undefined as never)).status).toBe(400);
    expect(asked).toHaveLength(2);
  });
});
