/** Integration tests for the routes of an agent's versions. MSW stands in for keelgate-agents. */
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
import { GET as LIST } from './route';
import { POST as RESTORE } from './[digest]/restore/route';
import { GET as OF_RUN } from '../../../runs/[runId]/configuration/route';

const API = 'http://test-agents/api/v1';
const request = (method = 'GET') => new NextRequest('http://localhost/api/agents', { method });
const params = <T>(value: T) => ({ params: Promise.resolve(value) }) as never;

beforeEach(() => {
  vi.mocked(isSessionValid).mockReturnValue(true);
});

describe('the configuration routes', () => {
  it("returns the agent's versions", async () => {
    const body = { configurations: [], can_restore: true, limit: 20 };
    server.use(http.get(`${API}/agent-types/at-1/configurations`, () => HttpResponse.json(body)));
    const res = await LIST(request(), params({ typeId: 'at-1' }));
    expect(res.status).toBe(200);
    expect(await res.json()).toEqual(body);
  });

  it('restores a version', async () => {
    const body = { digest: 'd1', restored: ['model'], not_restored: [] };
    server.use(
      http.post(`${API}/agent-types/at-1/configurations/d1/restore`, () => HttpResponse.json(body)),
    );
    const res = await RESTORE(request('POST'), params({ typeId: 'at-1', digest: 'd1' }));
    expect(await res.json()).toEqual(body);
  });

  it('passes the refusal of an agent of a repository through', async () => {
    server.use(
      http.post(`${API}/agent-types/at-1/configurations/d1/restore`, () =>
        HttpResponse.json({ code: 'managed_by_resource', message: 'no' }, { status: 409 }),
      ),
    );
    const res = await RESTORE(request('POST'), params({ typeId: 'at-1', digest: 'd1' }));
    expect(res.status).toBe(409);
    expect(await res.json()).toEqual({ code: 'managed_by_resource', message: 'no' });
  });

  it('passes the 404 of a run without a configuration through', async () => {
    server.use(
      http.get(`${API}/runs/run-1/configuration`, () =>
        HttpResponse.json({ code: 'resource_not_found', message: 'none' }, { status: 404 }),
      ),
    );
    expect((await OF_RUN(request(), params({ runId: 'run-1' }))).status).toBe(404);
  });

  it('answers 401 without a session', async () => {
    vi.mocked(isSessionValid).mockReturnValue(false);
    expect((await LIST(request(), params({ typeId: 'a' }))).status).toBe(401);
    expect((await RESTORE(request('POST'), params({ typeId: 'a', digest: 'd' }))).status).toBe(401);
    expect((await OF_RUN(request(), params({ runId: 'r' }))).status).toBe(401);
  });
});
