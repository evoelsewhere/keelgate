/** The BFF routes of plugins over a mocked skills-service. */
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { http, HttpResponse } from 'msw';
import { NextRequest } from 'next/server';
import { server } from '@keelgate/test-utils';

vi.mock('@keelgate/server/config', () => ({
  config: { skillsServiceUrl: 'http://skills.test/v1' },
}));
vi.mock('@keelgate/server/session', () => ({
  getSession: vi.fn().mockResolvedValue({ accessToken: 'test-token' }),
  isSessionValid: vi.fn().mockReturnValue(true),
}));

import { GET as list } from './route';
import { GET as detail } from './[source]/[name]/route';
import { GET as file } from './[source]/[name]/file/route';
import { PUT as programs } from './[source]/[name]/programs/route';
import { PUT as options } from './[source]/[name]/options/route';
import { DELETE as disconnect, PUT as connect } from './[source]/[name]/servers/[server]/route';

const BASE = 'http://localhost/api/skills/plugins';
const params = (source = 'official', name = 'code-review') => ({
  params: Promise.resolve({ source, name }),
});
const put = (body: string) => new NextRequest(BASE, { method: 'PUT', body });

let asked: { method: string; url: string; auth: string | null; body: string }[];

beforeEach(() => {
  asked = [];
  server.use(
    http.all('http://skills.test/v1/*', async ({ request }) => {
      asked.push({
        method: request.method,
        url: request.url.replace('http://skills.test/v1', ''),
        auth: request.headers.get('authorization'),
        body: await request.text(),
      });
      return HttpResponse.json({ plugins: [], name: 'code-review' });
    }),
  );
});

describe('GET /api/skills/plugins', () => {
  it('lists the plugins with the search and source', async () => {
    const res = await list(new NextRequest(`${BASE}?search=review&source=official`));

    expect(await res.json()).toEqual({ data: [] });
    expect(asked).toMatchObject([
      { url: '/plugins?search=review&source=official', auth: 'Bearer test-token' },
    ]);
  });

  it('reads one plugin', async () => {
    const res = await detail(new NextRequest(BASE), params());

    expect(res.status).toBe(200);
    expect(asked).toMatchObject([{ url: '/plugins/official/code-review' }]);
  });

  it.each(['..', '.', ''])('refuses the name %j without asking', async (name) => {
    const res = await detail(new NextRequest(BASE), params('official', name));

    expect(res.status).toBe(404);
    expect(asked).toEqual([]);
  });
});

describe('GET …/file', () => {
  it('passes the path on and lets nothing keep the answer', async () => {
    const res = await file(new NextRequest(`${BASE}?path=scripts%2Frun.sh`), params());

    expect(res.headers.get('cache-control')).toBe('private, no-store');
    expect(res.headers.get('content-type')).toContain('application/json');
    expect(asked).toMatchObject([
      { url: '/plugins/official/code-review/file?path=scripts%2Frun.sh' },
    ]);
  });

  it('refuses a path that leaves the plugin', async () => {
    const res = await file(new NextRequest(`${BASE}?path=a%2F..%2Fb`), params());

    expect(res.status).toBe(404);
    expect(asked).toEqual([]);
  });
});

describe('PUT …/programs', () => {
  it('sends only the fields skills-service takes', async () => {
    const body = { accept: [{ id: 'hook:Stop-1', digest: 'abc', extra: 1 }], extra: true };
    const res = await programs(put(JSON.stringify(body)), params());

    expect(res.status).toBe(200);
    expect(asked).toMatchObject([{ method: 'PUT', url: '/plugins/official/code-review/programs' }]);
    expect(JSON.parse(asked[0]!.body)).toEqual({ accept: [{ id: 'hook:Stop-1', digest: 'abc' }] });
  });

  it.each([
    'not json',
    '{}',
    '{"accept":[{"id":"hook:Stop-1"}]}',
    '{"accept":[null]}',
    '{"revoke":"hook:Stop-1"}',
    '{"revoke":[1]}',
  ])('refuses %s', async (body) => {
    const res = await programs(put(body), params());

    expect(res.status).toBe(400);
    expect(asked).toEqual([]);
  });

  it('passes a changed digest through as a conflict', async () => {
    server.use(
      http.put('http://skills.test/v1/plugins/official/code-review/programs', () =>
        HttpResponse.json({ code: 'conflict', message: 'The plugin changed.' }, { status: 409 }),
      ),
    );

    const res = await programs(put('{"revoke":["hook:Stop-1"]}'), params());

    expect(res.status).toBe(409);
    expect(await res.json()).toMatchObject({ code: 'conflict' });
  });
});

describe('PUT …/options', () => {
  it('sends the values, null included', async () => {
    const body = { values: { site: 'eu', limit: 5, tags: ['a'], old: null } };

    const res = await options(put(JSON.stringify(body)), params());

    expect(res.status).toBe(200);
    expect(asked).toMatchObject([{ method: 'PUT', url: '/plugins/official/code-review/options' }]);
    expect(JSON.parse(asked[0]!.body)).toEqual(body);
  });

  it.each(['{}', '{"values":[]}', '{"values":{"a":{}}}'])('refuses %s', async (body) => {
    expect((await options(put(body), params())).status).toBe(400);
    expect(asked).toEqual([]);
  });

  it('passes the reason of each refused value on', async () => {
    const details = { fields: { site: 'Not a choice.' } };
    server.use(
      http.put('http://skills.test/v1/plugins/official/code-review/options', () =>
        HttpResponse.json(
          { code: 'invalid_request', message: 'Refused.', details },
          { status: 400 },
        ),
      ),
    );

    const res = await options(put('{"values":{"site":"x"}}'), params());

    expect(await res.json()).toMatchObject({ details });
  });
});

describe('…/servers/[server]', () => {
  const at = { params: Promise.resolve({ source: 'official', name: 'p', server: 'tracker' }) };

  it('connects with the digest and disconnects', async () => {
    await connect(put('{"server":"tracker-mcp","digest":"abc","extra":1}'), at);
    await disconnect(new NextRequest(BASE, { method: 'DELETE' }), at);

    expect(asked.map((a) => [a.method, a.url])).toEqual([
      ['PUT', '/plugins/official/p/servers/tracker'],
      ['DELETE', '/plugins/official/p/servers/tracker'],
    ]);
    expect(JSON.parse(asked[0]!.body)).toEqual({ server: 'tracker-mcp', digest: 'abc' });
  });

  it('refuses a request without a digest', async () => {
    expect((await connect(put('{"server":"x"}'), at)).status).toBe(400);
    expect(asked).toEqual([]);
  });
});
