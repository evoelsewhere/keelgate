/**
 * The inline token refresh in the proxy re-seals the session cookie. iron-session
 * is mocked to hand back the stored session and capture the re-sealed one; MSW
 * answers the identity service's refresh.
 */
import { describe, it, expect, vi, beforeAll, afterAll } from 'vitest';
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
