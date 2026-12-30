/** Integration tests for the memory routes of the BFF. MSW stands in for keelgate-agents. */
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { http, HttpResponse } from 'msw';
import { NextRequest } from 'next/server';
import { server } from '@keelgate/test-utils';

vi.mock('@keelgate/server/config', () => ({
  config: { keelgateAgentsUrl: 'http://test-agents' },
}));
vi.mock('@keelgate/server/session', () => ({
  getSession: vi.fn(async () => ({ accessToken: 'test-access-token', tenantId: 't' })),
  isSessionValid: vi.fn(),
}));

import { isSessionValid } from '@keelgate/server/session';
import * as list from './route';
import * as repositories from './repositories/route';
import * as waiting from './waiting/route';
import * as one from './[id]/route';
import * as ofRun from '../runs/[runId]/memories/route';

const API = 'http://test-agents/api/v1';
const request = (path: string, method = 'GET', body?: unknown) =>
  new NextRequest(`http://localhost/api/agents/${path}`, {
    method,
    ...(body !== undefined && { body: JSON.stringify(body) }),
  });
const params = <T>(value: T) => ({ params: Promise.resolve(value) }) as never;

let seen: { url: string; auth: string | null; body?: unknown }[] = [];
const record = (answer: object, status = 200) =>
  http.all(`${API}/*`, async ({ request: r }) => {
    const text = await r.text();
    seen.push({
      url: r.url.replace(API, ''),
      auth: r.headers.get('Authorization'),
      ...(text && { body: JSON.parse(text) }),
    });
    return HttpResponse.json(answer, { status });
  });

beforeEach(() => {
  seen = [];
  vi.mocked(isSessionValid).mockReturnValue(true);
});

describe('the memory routes', () => {
  it('passes one owner on and no other parameter', async () => {
    server.use(record({ memories: [], can_write: true }));
    const res = await list.GET(request('memories?repository=github.com%2Fo%2Fn&debug=1'));
    expect(res.status).toBe(200);
    expect(await res.json()).toEqual({ memories: [], can_write: true });
    expect(seen).toEqual([
      { url: '/memories?repository=github.com%2Fo%2Fn', auth: 'Bearer test-access-token' },
    ]);
  });

  it('adds a memory', async () => {
    server.use(record({ id: 'mem-1' }, 201));
    const body = { agent_type_id: 'at-1', text: 'A note', reason: '', sources: [] };
    const res = await list.POST(request('memories', 'POST', body));
    expect(res.status).toBe(201);
    expect(seen[0]).toMatchObject({ url: '/memories', body });
  });

  it('changes a memory and passes a conflict through', async () => {
    server.use(record({ code: 'conflict', message: 'the memory changed' }, 409));
    const body = { version: 1, decision: 'accept' };
    const res = await one.PATCH(request('memories/mem-1', 'PATCH', body), params({ id: 'mem-1' }));
    expect(res.status).toBe(409);
    expect(await res.json()).toEqual({ code: 'conflict', message: 'the memory changed' });
    expect(seen[0]).toMatchObject({ url: '/memories/mem-1', body });
  });

  it('refuses a body that is no object', async () => {
    const res = await one.PATCH(request('memories/mem-1', 'PATCH', []), params({ id: 'mem-1' }));
    expect(res.status).toBe(400);
  });

  it('lists the repositories, and passes a refusal through', async () => {
    server.use(record({ code: 'forbidden', message: 'no' }, 403));
    expect((await repositories.GET(request('memories/repositories'))).status).toBe(403);
    expect(seen[0]?.url).toBe('/memories/repositories');
  });

  it('reads what waits for a decision', async () => {
    server.use(record({ owners: [], total: 0, to_decide: 0 }));
    const res = await waiting.GET(request('memories/waiting'));
    expect(await res.json()).toEqual({ owners: [], total: 0, to_decide: 0 });
    expect(seen).toEqual([{ url: '/memories/waiting', auth: 'Bearer test-access-token' }]);
  });

  it('reads the memories of a run', async () => {
    server.use(record({ memories: [], proposal: null }));
    const res = await ofRun.GET(request('runs/run-1/memories'), params({ runId: 'run-1' }));
    expect(await res.json()).toEqual({ memories: [], proposal: null });
    expect(seen[0]?.url).toBe('/runs/run-1/memories');
  });

  it('answers 401 without a session', async () => {
    vi.mocked(isSessionValid).mockReturnValue(false);
    expect((await list.GET(request('memories?agent_type_id=a'))).status).toBe(401);
    expect((await list.POST(request('memories', 'POST', {}))).status).toBe(401);
    const change = one.PATCH(request('memories/m', 'PATCH', {}), params({ id: 'm' }));
    expect((await change).status).toBe(401);
    expect((await repositories.GET(request('memories/repositories'))).status).toBe(401);
    expect((await waiting.GET(request('memories/waiting'))).status).toBe(401);
  });
});
