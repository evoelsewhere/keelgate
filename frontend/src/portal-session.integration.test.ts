/**
 * The portal's session: one renewal for the requests that carry the same expired
 * session, 401 for an API call without one, and a name read as UTF-8. iron-session
 * is real; MSW answers the identity service.
 */
import { describe, it, expect, vi, beforeAll, beforeEach, afterAll } from 'vitest';
import { http, HttpResponse, delay } from 'msw';
import { sealData, unsealData } from 'iron-session';
import { NextRequest } from 'next/server';
import { server } from '@keelgate/test-utils';
import {
  createBackendSessionResponse,
  createSessionPayload,
} from '@keelgate/test-utils/factories/session';

const jar = vi.hoisted(() => ({ get: vi.fn(), set: vi.fn() }));
vi.mock('next/headers', () => ({ cookies: vi.fn().mockResolvedValue(jar) }));
vi.mock('@keelgate/server/config', () => ({
  config: { keelgateApiUrl: 'http://test-keelgate-api', policyGatewayUrl: 'http://policy' },
}));

import { proxy } from './proxy';

const SECRET = 'test-bff-secret-that-is-at-least-32-chars!';
const IDENTITY = 'http://test-keelgate-api/identity/session';

beforeAll(() => {
  vi.stubEnv('BFF_SESSION_SECRET', SECRET);
  vi.stubEnv('KEELGATE_API_URL', 'http://test-keelgate-api');
});
afterAll(() => vi.unstubAllEnvs());

let sessions = 0;
let refreshToken = '';
// Each test has a session of its own: the proxy keeps renewals by refresh token.
beforeEach(() => {
  refreshToken = `refresh-${++sessions}`;
});

async function cookie(expiresIn: number): Promise<string> {
  const payload = createSessionPayload({ refreshToken });
  const expiresAt = Math.floor(Date.now() / 1000) + expiresIn;
  return `keelgate_session=${await sealData({ ...payload, expiresAt }, { password: SECRET })}`;
}

function request(path: string, cookieHeader?: string): NextRequest {
  return new NextRequest(`https://portal.test${path}`, {
    headers: cookieHeader ? { cookie: cookieHeader } : {},
  });
}

/** The identity service takes a refresh token once, as the real one does. */
function identityTakingEachTokenOnce() {
  const calls: string[] = [];
  server.use(
    http.post(IDENTITY, async ({ request: req }) => {
      const { refresh_token: token } = (await req.json()) as { refresh_token: string };
      const used = calls.includes(token);
      calls.push(token);
      if (used) return HttpResponse.json({ code: 'unauthorized' }, { status: 401 });
      await delay(20);
      return HttpResponse.json(createBackendSessionResponse({}));
    }),
  );
  return calls;
}

function outcome(res: Response) {
  return {
    status: res.status,
    renewed: /keelgate_session=[^;]{20,}/.test(res.headers.get('set-cookie') ?? ''),
  };
}

describe('renewing a session', () => {
  it('renews once for requests at the same time and answers each', async () => {
    const calls = identityTakingEachTokenOnce();
    const c = await cookie(-10);

    const answers = await Promise.all([
      proxy(request('/api/agents/runs', c)),
      proxy(request('/api/agents/types', c)),
    ]);

    expect(answers.map(outcome)).toEqual([
      { status: 200, renewed: true },
      { status: 200, renewed: true },
    ]);
    expect(calls).toHaveLength(1);
  });

  it('answers a request that still carries the old cookie after the renewal', async () => {
    const calls = identityTakingEachTokenOnce();
    const c = await cookie(-10);

    await proxy(request('/api/agents/runs', c));
    const late = await proxy(request('/agents', c));

    expect(outcome(late)).toEqual({ status: 200, renewed: true });
    expect(calls).toHaveLength(1);
  });

  it('forgets a renewal after a minute', async () => {
    const calls = identityTakingEachTokenOnce();
    const c = await cookie(-10);
    const start = Date.now();

    await proxy(request('/api/agents/runs', c));
    const clock = vi.spyOn(Date, 'now').mockReturnValue(start + 61_000);
    const later = await proxy(request('/api/agents/runs', c));
    clock.mockRestore();

    expect(later.status).toBe(401);
    expect(calls).toHaveLength(2);
  });

  it('leads a page to sign-in and answers an API call 401 when the renewal is refused', async () => {
    server.use(http.post(IDENTITY, () => HttpResponse.json({}, { status: 401 })));
    const c = await cookie(-10);

    const page = await proxy(request('/agents', c));
    const api = await proxy(request('/api/agents/runs', c));

    expect(page.headers.get('location')).toBe('https://portal.test/login?next=%2Fagents');
    expect(api.status).toBe(401);
    expect(await api.json()).toEqual({ code: 'unauthorized', message: 'No valid session' });
    // The dead session is removed.
    expect(api.headers.get('set-cookie')).toContain('keelgate_session=;');
  });

  it('tries again after a renewal that failed once', async () => {
    let calls = 0;
    server.use(
      http.post(IDENTITY, () =>
        ++calls === 1 ? HttpResponse.error() : HttpResponse.json(createBackendSessionResponse({})),
      ),
    );
    const c = await cookie(-10);

    const first = await proxy(request('/api/agents/runs', c));
    const second = await proxy(request('/api/agents/runs', c));

    expect([first.status, second.status]).toEqual([401, 200]);
  });
});

describe('a request without a session', () => {
  it('answers an API call 401 and does not redirect it', async () => {
    const res = await proxy(request('/api/agents/runs'));

    expect([res.status, res.headers.get('location')]).toEqual([401, null]);
    expect(await res.json()).toEqual({ code: 'unauthorized', message: 'No valid session' });
  });

  it('leads a page to sign-in and back', async () => {
    const res = await proxy(request('/agents'));

    expect(res.headers.get('location')).toBe('https://portal.test/login?next=%2Fagents');
  });

  it('passes the callback of an integration link to its handler', async () => {
    const res = await proxy(request('/api/integration-links/callback?code=c&state=s'));

    expect([res.status, res.headers.get('location')]).toEqual([200, null]);
  });
});

describe('signing in', () => {
  it('keeps the accents of a name', async () => {
    const { POST } = await import('./app/api/auth/session/route');
    const encode = (value: unknown) => Buffer.from(JSON.stringify(value)).toString('base64url');
    const claims = {
      sub: 'u',
      exp: Math.floor(Date.now() / 1000) + 900,
      keelgate: { tenant_id: 'acme', display_name: 'Trần Thị Ánh', claims: {} },
    };
    const access_token = `${encode({ alg: 'none' })}.${encode(claims)}.x`;
    server.use(
      http.post(IDENTITY, () =>
        HttpResponse.json({ ...createBackendSessionResponse({}), access_token }),
      ),
      http.get('http://policy/policy/scopes', () => HttpResponse.json({ scopes: [] })),
    );
    jar.get.mockReturnValue(undefined);

    await POST(
      new Request('https://portal.test/api/auth/session', {
        method: 'POST',
        body: JSON.stringify({ id_token: 'x', tenant_id: 'acme' }),
      }),
    );

    const sealed = jar.set.mock.calls
      .map((args) => (typeof args[0] === 'string' ? args : [args[0].name, args[0].value]))
      .find(([name]) => name === 'keelgate_session')?.[1] as string;
    const data = await unsealData<{ user: { name: string } }>(sealed, { password: SECRET });
    expect(data.user.name).toBe('Trần Thị Ánh');
  });
});
