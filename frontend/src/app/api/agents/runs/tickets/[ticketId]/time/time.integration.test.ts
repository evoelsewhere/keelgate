/** Integration tests for GET /api/agents/runs/tickets/{ticketId}/time. MSW stands in for keelgate-agents. */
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

const TIME_URL = 'http://test-agents/api/v1/runs/tickets/:id/time';
const get = (ticketId: string) =>
  GET(new NextRequest('http://localhost/api/agents/runs/tickets/x/time'), {
    params: Promise.resolve({ ticketId }),
  });

describe('GET /api/agents/runs/tickets/{ticketId}/time', () => {
  beforeEach(() => {
    vi.mocked(getSession).mockResolvedValue({
      accessToken: 'test-access-token',
      tenantId: 'test-tenant',
    } as never);
  });

  it('asks for the ticket as the caller and returns its time', async () => {
    const asked: string[] = [];
    server.use(
      http.get(TIME_URL, ({ request }) => {
        asked.push(new URL(request.url).pathname, request.headers.get('Authorization') ?? '');
        return HttpResponse.json({ ticket_id: 't', runs: 2 });
      }),
    );

    const res = await get('a/b');

    expect(await res.json()).toEqual({ data: { ticket_id: 't', runs: 2 } });
    expect(asked).toEqual(['/api/v1/runs/tickets/a%2Fb/time', 'Bearer test-access-token']);
  });

  it('passes a ticket that is not there on', async () => {
    server.use(
      http.get(TIME_URL, () =>
        HttpResponse.json({ code: 'not_found', message: 'ticket not found' }, { status: 404 }),
      ),
    );
    expect((await get('t')).status).toBe(404);
  });
});
