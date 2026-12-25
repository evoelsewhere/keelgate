/** Integration tests for GET /api/agents/runs/tickets. MSW stands in for keelgate-agents. */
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

const TICKETS_URL = 'http://test-agents/api/v1/runs/tickets';
const get = (query = '') =>
  GET(new NextRequest(`http://localhost/api/agents/runs/tickets${query}`));

describe('GET /api/agents/runs/tickets', () => {
  beforeEach(() => {
    vi.mocked(getSession).mockResolvedValue({
      accessToken: 'test-access-token',
      tenantId: 'test-tenant',
    } as never);
  });

  it('passes the page on and returns the tickets', async () => {
    const asked: string[] = [];
    server.use(
      http.get(TICKETS_URL, ({ request }) => {
        asked.push(new URL(request.url).search);
        return HttpResponse.json({ tickets: [], next_cursor: null });
      }),
    );

    const res = await get('?limit=25&cursor=a%26b&other=1');

    expect(await res.json()).toEqual({ data: { tickets: [], next_cursor: null } });
    expect(asked).toEqual(['?limit=25&cursor=a%26b']);
  });

  it('passes a refusal on', async () => {
    server.use(
      http.get(TICKETS_URL, () =>
        HttpResponse.json({ code: 'forbidden', message: 'no' }, { status: 403 }),
      ),
    );
    expect((await get()).status).toBe(403);
  });
});
