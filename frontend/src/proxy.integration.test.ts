/**
 * The inline token refresh in the proxy re-seals the session cookie. iron-session
 * is mocked to hand back the stored session and capture the re-sealed one; MSW
 * answers the identity service's refresh.
 */
import { describe, it, expect, vi, beforeAll, afterAll, beforeEach, afterEach } from 'vitest';
import { http, HttpResponse } from 'msw';
import type { IronSession } from 'iron-session';
import { NextRequest } from 'next/server';
import { server } from '@keelgate/test-utils';
import {
  createBackendSessionResponse,
  createSessionPayload,
} from '@keelgate/test-utils/factories/session';
import type { SessionPayload } from '@keelgate/server/auth-config';

vi.mock('iron-session', () => ({
  getIronSession: vi.fn(),
}));

import { getIronSession } from 'iron-session';
import { proxy } from './proxy';

beforeAll(() => {
  vi.stubEnv('BFF_SESSION_SECRET', 'test-bff-secret-that-is-at-least-32-chars!');
  vi.stubEnv('KEELGATE_API_URL', 'http://test-keelgate-api');
});

afterAll(() => {
  vi.unstubAllEnvs();
});

describe('proxy token refresh', () => {
  it('keeps a locked tenant locked', async () => {
    const stored = {
      ...createSessionPayload({ apiAuthoring: false }),
      expiresAt: Math.floor(Date.now() / 1000) + 60,
      save: vi.fn(),
      destroy: vi.fn(),
    };
    const resealed = { save: vi.fn().mockResolvedValue(undefined) } as Partial<SessionPayload> & {
      save: () => Promise<void>;
    };
    vi.mocked(getIronSession)
      .mockResolvedValueOnce(stored as unknown as IronSession<SessionPayload>)
      .mockResolvedValueOnce(resealed as unknown as IronSession<SessionPayload>);
    server.use(
      http.post('http://test-keelgate-api/identity/session', () =>
        HttpResponse.json(createBackendSessionResponse({ api_authoring: false })),
      ),
    );

    await proxy(new NextRequest('https://local.keelgate.evoelsewhere.asia/agents'));

    expect(resealed.save).toHaveBeenCalled();
    expect(resealed.apiAuthoring).toBe(false);
  });

  it('takes the tenant from the refreshed token', async () => {
    const stored = {
      // The proxy keeps a renewal by its refresh token, so each test has its own.
      ...createSessionPayload({ tenantId: 'constellation', refreshToken: 'refresh-moved' }),
      expiresAt: Math.floor(Date.now() / 1000) + 60,
      save: vi.fn(),
      destroy: vi.fn(),
    };
    const resealed = { save: vi.fn().mockResolvedValue(undefined) } as Partial<SessionPayload> & {
      save: () => Promise<void>;
    };
    vi.mocked(getIronSession)
      .mockResolvedValueOnce(stored as unknown as IronSession<SessionPayload>)
      .mockResolvedValueOnce(resealed as unknown as IronSession<SessionPayload>);
    server.use(
      http.post('http://test-keelgate-api/identity/session', () =>
        HttpResponse.json(createBackendSessionResponse({}, undefined, 'keelgate')),
      ),
    );

    await proxy(new NextRequest('https://local.keelgate.evoelsewhere.asia/agents'));

    expect(resealed.tenantId).toBe('keelgate');
  });
});

/**
 * The consent page, the decision it posts and the return of an account link check the session
 * themselves, so the proxy neither redirects nor answers 401 on them. It still renews the access
 * token there: a person who is signed in stays signed in while an OAuth request waits.
 */
describe('proxy on a path that checks the session itself', () => {
  const CONSENT_PAGE =
    '/mcp/authorize?response_type=code&client_id=cli&redirect_uri=http%3A%2F%2F127.0.0.1%3A9876%2Fcallback&code_challenge=c&code_challenge_method=S256&state=abc';
  const OWN_SESSION_PATHS = [
    CONSENT_PAGE,
    '/api/mcp/authorize?client_id=cli&state=abc',
    '/api/integration-links/callback?code=c1&state=s1',
  ];

  beforeEach(() => {
    vi.mocked(getIronSession).mockReset();
  });
  // A test that never reads the session must not leave its queued answer to the next one.
  afterEach(() => {
    vi.mocked(getIronSession).mockReset();
  });

  /** A stored session whose access token has `left` seconds to go, and the cookie re-sealed from it. */
  function signedIn(left: number, refreshToken: string) {
    const stored = {
      ...createSessionPayload({ refreshToken }),
      expiresAt: Math.floor(Date.now() / 1000) + left,
      save: vi.fn(),
      destroy: vi.fn(),
    };
    const resealed = { save: vi.fn().mockResolvedValue(undefined) } as Partial<SessionPayload> & {
      save: () => Promise<void>;
    };
    vi.mocked(getIronSession)
      .mockResolvedValueOnce(stored as unknown as IronSession<SessionPayload>)
      .mockResolvedValueOnce(resealed as unknown as IronSession<SessionPayload>);
    return { stored, resealed };
  }

  /** Answers the identity service's renewal, and counts how often it was asked. */
  function identityAnswers(status: number) {
    let asked = 0;
    server.use(
      http.post('http://test-keelgate-api/identity/session', () => {
        asked += 1;
        return status === 200
          ? HttpResponse.json(createBackendSessionResponse({}, undefined, 'keelgate'))
          : HttpResponse.json({ code: 'unauthorized' }, { status });
      }),
    );
    return () => asked;
  }

  const run = (path: string) =>
    proxy(new NextRequest(`https://local.keelgate.evoelsewhere.asia${path}`));

  /** The request reached the page or the route: the proxy neither redirected nor refused it. */
  function passedOn(res: Response) {
    expect(res.headers.get('location')).toBeNull();
    expect(res.status).toBe(200);
  }

  it.each(OWN_SESSION_PATHS)('renews the access token with a minute left on %s', async (path) => {
    const { resealed } = signedIn(60, `renew-soon-${path}`);
    const asked = identityAnswers(200);

    const res = await run(path);

    expect(asked()).toBe(1);
    expect(resealed.save).toHaveBeenCalled();
    passedOn(res);
  });

  it.each(OWN_SESSION_PATHS)('renews an access token that has run out on %s', async (path) => {
    const { stored, resealed } = signedIn(-60, `renew-expired-${path}`);
    const asked = identityAnswers(200);

    const res = await run(path);

    expect(asked()).toBe(1);
    expect(resealed.save).toHaveBeenCalled();
    expect(stored.destroy).not.toHaveBeenCalled();
    passedOn(res);
  });

  it.each(OWN_SESSION_PATHS)('passes a request without a session on, on %s', async (path) => {
    vi.mocked(getIronSession).mockResolvedValueOnce({} as unknown as IronSession<SessionPayload>);

    const res = await run(path);

    expect(getIronSession).toHaveBeenCalled();
    passedOn(res);
  });

  it.each(OWN_SESSION_PATHS)(
    'passes the request on and clears the session when the renewal is refused, on %s',
    async (path) => {
      const { stored } = signedIn(-60, `renew-refused-${path}`);
      const asked = identityAnswers(401);

      const res = await run(path);

      expect(asked()).toBe(1);
      expect(stored.destroy).toHaveBeenCalled();
      passedOn(res);
    },
  );
});

describe('proxy without a session', () => {
  async function loginAddress(path: string) {
    vi.mocked(getIronSession).mockResolvedValueOnce({} as unknown as IronSession<SessionPayload>);
    const res = await proxy(new NextRequest(`https://local.keelgate.evoelsewhere.asia${path}`));
    return new URL(res.headers.get('location') ?? '');
  }

  it('keeps the query of the return from GitHub through sign-in', async () => {
    const login = await loginAddress('/integrations/github/created?code=c1&state=s1');

    expect(login.pathname).toBe('/login');
    expect(login.searchParams.get('next')).toBe('/integrations/github/created?code=c1&state=s1');
  });

  it('drops the query of any other page', async () => {
    const login = await loginAddress('/integrations/github/installed/x?installation_id=1');

    expect(login.searchParams.get('next')).toBe('/integrations/github/installed/x');
  });
});

describe('?theme=default', () => {
  const signedOut = () =>
    vi.mocked(getIronSession).mockResolvedValueOnce({} as IronSession<SessionPayload>);

  it('tells only the request that asks to draw the default theme', async () => {
    const asked = await proxy(new NextRequest('http://localhost/login?theme=default'));
    expect(asked.headers.get('x-middleware-request-x-theme-override')).toBe('default');
    const other = await proxy(new NextRequest('http://localhost/login'));
    expect(other.headers.get('x-middleware-request-x-theme-override')).toBeNull();
  });

  it('keeps the parameter through sign-in', async () => {
    signedOut();
    const res = await proxy(new NextRequest('http://localhost/settings/platform?theme=default'));
    const login = new URL(res.headers.get('location')!);
    expect(login.pathname).toBe('/login');
    expect(login.searchParams.get('theme')).toBe('default');
    expect(login.searchParams.get('next')).toBe('/settings/platform?theme=default');
  });
});
