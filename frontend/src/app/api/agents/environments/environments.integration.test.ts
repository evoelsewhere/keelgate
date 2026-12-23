/**
 * Integration tests for the environments BFF routes. MSW stands in for
 * keelgate-agents and the session is mocked.
 */
import { beforeEach, describe, expect, it, vi } from 'vitest';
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
import { PUT } from './[id]/route';
import { DELETE as CLEAR, GET as RESULTS } from './[id]/setup/route';
import { getSession } from '@keelgate/server/session';

const session = {
  user: { sub: 'sub', email: 'test@keelgate.test', name: 'Test' },
  accessToken: 'token',
  refreshToken: 'refresh',
  expiresAt: Math.floor(Date.now() / 1000) + 3600,
  tenantId: 'tenant',
};

describe('environments BFF routes', () => {
  beforeEach(() => {
    vi.mocked(getSession).mockResolvedValue(session as never);
  });

  it('forwards the sandbox image and size on create', async () => {
    let received: unknown;
    server.use(
      http.post('http://test-agents/api/v1/environments', async ({ request }) => {
        received = await request.json();
        return HttpResponse.json({ id: 'env-1' }, { status: 201 });
      }),
    );
    const res = await POST(
      new NextRequest('http://localhost/api/agents/environments', {
        method: 'POST',
        body: JSON.stringify({
          slug: 'go',
          name: 'Go services',
          sandbox_image: 'acme-go',
          size: { cpu: '4', memory: '8Gi', disk: '20Gi' },
        }),
      }),
    );
    expect(res.status).toBe(201);
    expect(received).toEqual({
      slug: 'go',
      name: 'Go services',
      description: '',
      sandbox_image: 'acme-go',
      size: { cpu: '4', memory: '8Gi', disk: '20Gi' },
      egress_hosts: [],
      connectors: [],
      software: [],
      variables: [],
      setup_script: '',
    });
  });

  it('forwards the slug and the name on update', async () => {
    let received: unknown;
    server.use(
      http.put('http://test-agents/api/v1/environments/env-1', async ({ request }) => {
        received = await request.json();
        return HttpResponse.json({ id: 'env-1' });
      }),
    );
    const res = await PUT(
      new NextRequest('http://localhost/api/agents/environments/env-1', {
        method: 'PUT',
        body: JSON.stringify({ slug: 'go', name: 'Go services' }),
      }),
      { params: Promise.resolve({ id: 'env-1' }) },
    );
    expect(res.status).toBe(200);
    expect(received).toMatchObject({ slug: 'go', name: 'Go services' });
  });

  it.each(['create', 'update'])(
    'forwards the software, variables and setup script on %s',
    async (action) => {
      let received: Record<string, unknown> | undefined;
      const record = async ({ request }: { request: Request }) => {
        received = (await request.json()) as Record<string, unknown>;
        return HttpResponse.json({ id: 'env-1' });
      };
      server.use(
        http.post('http://test-agents/api/v1/environments', record),
        http.put('http://test-agents/api/v1/environments/env-1', record),
      );
      const extras = {
        software: [{ name: 'postgresql', version: '18', memory: '2Gi' }, { name: 'custom/search' }],
        variables: [{ name: 'LOG_LEVEL', value: 'debug' }],
        setup_script: 'npm ci\n',
      };
      const request = new NextRequest('http://localhost/api/agents/environments', {
        method: action === 'create' ? 'POST' : 'PUT',
        body: JSON.stringify({ name: 'Go services', ...extras }),
      });
      if (action === 'create') await POST(request);
      else await PUT(request, { params: Promise.resolve({ id: 'env-1' }) });
      expect(received).toMatchObject(extras);
    },
  );

  it('reads and clears the setup results, and passes a refusal on', async () => {
    const url = 'http://test-agents/api/v1/environments/env-1/setup';
    let cleared = false;
    server.use(
      http.get(url, () => HttpResponse.json({ results: [{ run_id: 'r1', status: 'ready' }] })),
      http.delete(url, () => {
        cleared = true;
        return new HttpResponse(null, { status: 204 });
      }),
    );
    const request = () => new NextRequest('http://localhost/api/agents/environments/env-1/setup');
    const context = { params: Promise.resolve({ id: 'env-1' }) };

    const read = await RESULTS(request(), context);
    expect(await read.json()).toEqual({ data: [{ run_id: 'r1', status: 'ready' }] });
    expect((await CLEAR(request(), context)).status).toBe(204);
    expect(cleared).toBe(true);

    server.use(
      http.delete(url, () =>
        HttpResponse.json({ code: 'forbidden', message: 'missing scope' }, { status: 403 }),
      ),
    );
    const refused = await CLEAR(request(), context);
    expect(refused.status).toBe(403);
    expect(await refused.json()).toEqual({ code: 'forbidden', message: 'missing scope' });
  });
});
