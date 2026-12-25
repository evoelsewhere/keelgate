/** Integration tests for POST /api/agents/runs/{runId}/front. MSW stands in for keelgate-agents. */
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

import { POST } from './route';
import { getSession } from '@keelgate/server/session';

const post = () =>
  POST(new NextRequest('http://localhost/api/agents/runs/run-1/front', { method: 'POST' }), {
    params: Promise.resolve({ runId: 'run-1' }),
  });

describe('POST /api/agents/runs/{runId}/front', () => {
  beforeEach(() => {
    vi.mocked(getSession).mockResolvedValue({
      accessToken: 'test-access-token',
      tenantId: 'test-tenant',
    } as never);
  });

  it('moves the run with the token of the person and returns its new place', async () => {
    let token: string | null = null;
    server.use(
      http.post('http://test-agents/api/v1/runs/run-1/front', ({ request }) => {
        token = request.headers.get('Authorization');
        return HttpResponse.json({ run: { run_id: 'run-1', place: 1 }, moved: true });
      }),
    );
    const res = await post();
    expect(await res.json()).toEqual({ run: { run_id: 'run-1', place: 1 }, moved: true });
    expect(token).toBe('Bearer test-access-token');
  });

  it('passes a refusal on with its reason', async () => {
    server.use(
      http.post('http://test-agents/api/v1/runs/run-1/front', () =>
        HttpResponse.json(
          { code: 'conflict', message: 'the run is not queued any more' },
          { status: 409 },
        ),
      ),
    );
    const res = await post();
    expect(res.status).toBe(409);
    expect((await res.json()).message).toBe('the run is not queued any more');
  });
});
