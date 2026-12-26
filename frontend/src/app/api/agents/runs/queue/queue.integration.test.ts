/** Integration tests for GET /api/agents/runs/queue. MSW stands in for keelgate-agents. */
import { describe, it, expect, vi, beforeEach } from 'vitest';
import { http, HttpResponse } from 'msw';
import { NextRequest } from 'next/server';
import { server } from '@keelgate/test-utils';

vi.mock('@keelgate/server/config', () => ({
  config: { keelgateAgentsUrl: 'http://test-agents' },
}));

vi.mock('@keelgate/server/session', () => ({
  getSession: vi.fn(),
  isSessionValid: vi.fn().mockReturnValue(true),
}));

import { GET } from './route';
import { getSession } from '@keelgate/server/session';

const QUEUE_URL = 'http://test-agents/api/v1/runs/queue';
const get = (query = '') => GET(new NextRequest(`http://localhost/api/agents/runs/queue${query}`));

describe('GET /api/agents/runs/queue', () => {
  beforeEach(() => {
    vi.mocked(getSession).mockResolvedValue({
      accessToken: 'test-access-token',
      tenantId: 'test-tenant',
    } as never);
  });

  it('asks keelgate-agents for the runs named and returns what they wait for', async () => {
    const asked: string[][] = [];
    server.use(
      http.get(QUEUE_URL, ({ request }) => {
        asked.push(new URL(request.url).searchParams.getAll('run_id'));
        return HttpResponse.json({ runs: [{ run_id: 'a&b', reason: 'turn' }], total: 1 });
      }),
    );

    const res = await get(`?run_id=${encodeURIComponent('a&b')}&run_id=c`);
    await get();

    expect(res.status).toBe(200);
    expect(await res.json()).toEqual({ data: [{ run_id: 'a&b', reason: 'turn' }], total: 1 });
    expect(asked).toEqual([['a&b', 'c'], []]);
  });

  it('passes a refusal on', async () => {
    server.use(
      http.get(QUEUE_URL, () =>
        HttpResponse.json({ code: 'forbidden', message: 'no' }, { status: 403 }),
      ),
    );
    expect((await get()).status).toBe(403);
  });
});
