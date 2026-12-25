/** Integration tests for the BFF routes of connections, MCP servers and OAuth clients. */
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { http, HttpResponse } from 'msw';
import { NextRequest } from 'next/server';
import { server } from '@keelgate/test-utils';

vi.mock('@keelgate/server/config', () => ({
  config: { keelgateAgentsUrl: 'http://agents', toolGatewayUrl: 'http://tools' },
}));
vi.mock('@keelgate/server/session', () => ({
  getSession: vi.fn().mockResolvedValue({ accessToken: 'test-token' }),
  isSessionValid: vi.fn(),
}));

import { isSessionValid } from '@keelgate/server/session';
import { GET as connectors } from './agents/connectors/route';
import { GET as mcpTools } from './agents/mcp-tools/route';
import { POST as create } from './connections/route';
import { DELETE as remove, PATCH as change } from './mcp-servers/[name]/route';
import { POST as test } from './mcp-server-test/route';

const request = (method: string, body?: object) =>
  new NextRequest('http://localhost/api/x', {
    method,
    ...(body && { body: JSON.stringify(body) }),
  });
const named = (name: string) => ({ params: Promise.resolve({ name }) });

let seen: { url: string; method: string; authorization: string | null }[] = [];
beforeEach(() => {
  seen = [];
  vi.mocked(isSessionValid).mockReturnValue(true);
});

const upstream = (answer: () => Response) =>
  server.use(
    http.all(/^http:\/\/(agents|tools)\//, ({ request: r }) => {
      seen.push({ url: r.url, method: r.method, authorization: r.headers.get('Authorization') });
      return answer();
    }),
  );

describe('console item routes', () => {
  it('forwards a write with the session token', async () => {
    upstream(() => HttpResponse.json({ name: 'acme' }, { status: 201 }));
    const res = await create(request('POST', { name: 'acme' }));
    expect(res.status).toBe(201);
    expect(seen).toEqual([
      {
        url: 'http://agents/api/v1/connections',
        method: 'POST',
        authorization: 'Bearer test-token',
      },
    ]);
  });

  it('passes on the details of a refused delete', async () => {
    const refusal = { code: 'in_use', message: 'used', details: { agents: [], others: 1 } };
    upstream(() => HttpResponse.json(refusal, { status: 409 }));
    const res = await remove(request('DELETE'), named('tracker'));
    expect(res.status).toBe(409);
    expect(await res.json()).toEqual(refusal);
  });

  it('answers a name the URL would resolve as not found', async () => {
    upstream(() => HttpResponse.json({}));
    const res = await change(request('PATCH', {}), named('..'));
    expect(res.status).toBe(404);
    expect(seen).toHaveLength(0);
  });

  it('tests a server on the tool gateway', async () => {
    upstream(() => HttpResponse.json({ ok: true, tools: [] }));
    await test(request('POST', { server: 'tracker' }));
    expect(seen[0]!.url).toBe('http://tools/v1/mcp/servers/test');
  });

  it('does not repeat what a failing service said', async () => {
    upstream(() => HttpResponse.json({ message: 'boom secret' }, { status: 500 }));
    const res = await create(request('POST', {}));
    expect(res.status).toBe(502);
    expect(await res.text()).not.toContain('secret');
  });

  it('refuses without a session', async () => {
    vi.mocked(isSessionValid).mockReturnValue(false);
    expect((await create(request('POST', {}))).status).toBe(401);
  });
});

describe('the catalogues of the agent form', () => {
  it.each([
    ['connections', connectors],
    ['MCP servers', mcpTools],
  ])('answers an outage of the %s as one, not as an empty list', async (_what, GET) => {
    upstream(() => HttpResponse.json({ message: 'internal detail' }, { status: 503 }));
    const res = await GET(request('GET'));
    expect(res.status).toBe(502);
    expect(JSON.stringify(await res.json())).not.toContain('internal detail');
  });
});
