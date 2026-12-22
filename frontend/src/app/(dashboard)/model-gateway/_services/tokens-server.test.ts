import { afterAll, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import { http, HttpResponse } from 'msw';
import { server } from '@keelgate/test-utils/msw/server';

/**
 * Unit tests for fetchAllTenantUsers — walks pages of the identity
 * GET /identity/users endpoint until every user in the tenant has been
 * collected, since the identity API clamps `limit` to 100 server-side and
 * returns only one page per call (see issue #221: users past position 100,
 * sorted by display_name, were silently dropped when the caller assumed a
 * single limit=500 request returned everyone).
 */

const API_URL = 'http://keelgate-api.test';

function user(id: string) {
  return { id, email: `${id}@example.com`, display_name: id };
}

let fetchAllTenantUsers: typeof import('./tokens-server').fetchAllTenantUsers;
let revokePATInIdentity: typeof import('./tokens-server').revokePATInIdentity;
let updatePATScopesInIdentity: typeof import('./tokens-server').updatePATScopesInIdentity;

beforeAll(async () => {
  vi.stubEnv('KEELGATE_API_URL', API_URL);
  vi.stubEnv('KEELGATE_TRIGGERS_URL', 'http://keelgate-triggers.test');
  vi.stubEnv('INFERENCE_GATEWAY_URL', 'http://inference-gateway.test');
  vi.stubEnv('POLICY_GATEWAY_URL', 'http://policy-service.test');
  vi.stubEnv('POLICY_SERVICE_URL', 'http://policy-service.test');
  vi.stubEnv('KEELGATE_AGENTS_URL', 'http://keelgate-agents.test');
  vi.stubEnv('TOOL_GATEWAY_URL', 'http://tool-gateway.test');
  vi.stubEnv('SKILLS_SERVICE_URL', 'http://skills-service.test/v1');
  vi.stubEnv('KEELGATE_EVENTS_URL', 'http://keelgate-events.test/v1');

  ({ fetchAllTenantUsers, revokePATInIdentity, updatePATScopesInIdentity } =
    await import('./tokens-server'));
});

afterAll(() => {
  vi.unstubAllEnvs();
});

describe('fetchAllTenantUsers', () => {
  it('returns all users when the tenant has a single page', async () => {
    server.use(
      http.get(`${API_URL}/identity/users`, ({ request }) => {
        const url = new URL(request.url);
        expect(url.searchParams.get('page')).toBe('1');
        expect(url.searchParams.get('limit')).toBe('100');
        return HttpResponse.json({
          users: [user('u1'), user('u2')],
          total: 2,
          page: 1,
          limit: 100,
        });
      }),
    );

    const result = await fetchAllTenantUsers('token-abc');

    expect(result.ok).toBe(true);
    if (result.ok) {
      expect(result.users.map((u) => u.id)).toEqual(['u1', 'u2']);
    }
  });

  it('walks additional pages until every user has been collected', async () => {
    const allUsers = Array.from({ length: 101 }, (_, i) => user(`u${i + 1}`));
    let requestCount = 0;

    server.use(
      http.get(`${API_URL}/identity/users`, ({ request }) => {
        requestCount++;
        const url = new URL(request.url);
        const page = Number(url.searchParams.get('page'));
        const limit = Number(url.searchParams.get('limit'));
        const start = (page - 1) * limit;
        return HttpResponse.json({
          users: allUsers.slice(start, start + limit),
          total: allUsers.length,
          page,
          limit,
        });
      }),
    );

    const result = await fetchAllTenantUsers('token-abc');

    expect(requestCount).toBe(2);
    expect(result.ok).toBe(true);
    if (result.ok) {
      expect(result.users).toHaveLength(101);
      expect(result.users.map((u) => u.id)).toEqual(allUsers.map((u) => u.id));
    }
  });

  it('stops once the accumulated users reach total, without an extra request', async () => {
    let requestCount = 0;
    server.use(
      http.get(`${API_URL}/identity/users`, () => {
        requestCount++;
        return HttpResponse.json({
          users: [user('u1')],
          total: 1,
          page: 1,
          limit: 100,
        });
      }),
    );

    const result = await fetchAllTenantUsers('token-abc');

    expect(requestCount).toBe(1);
    expect(result.ok).toBe(true);
  });

  it('returns ok:false when a page request fails', async () => {
    server.use(
      http.get(`${API_URL}/identity/users`, () => new HttpResponse('boom', { status: 500 })),
    );

    const result = await fetchAllTenantUsers('token-abc');

    expect(result.ok).toBe(false);
  });
});

describe('a token id in the path', () => {
  const requests: string[] = [];

  beforeEach(() => {
    requests.length = 0;
    server.use(
      http.all(`${API_URL}/*`, ({ request }) => {
        requests.push(`${request.method} ${new URL(request.url).pathname}`);
        return new HttpResponse(null, { status: 204 });
      }),
    );
  });

  it('stays one segment, whatever it holds', async () => {
    await revokePATInIdentity('token-abc', '../users/u1');
    await updatePATScopesInIdentity('token-abc', 'a/b?c', { scopes: [] });
    expect(requests).toEqual([
      'DELETE /identity/tokens/..%2Fusers%2Fu1',
      'PATCH /identity/tokens/a%2Fb%3Fc/scopes',
    ]);
  });

  it('is not found when it is only dots, without a request', async () => {
    expect(await revokePATInIdentity('token-abc', '..')).toMatchObject({ ok: false, status: 404 });
    expect(await updatePATScopesInIdentity('token-abc', '..', { scopes: [] })).toMatchObject({
      ok: false,
      status: 404,
    });
    expect(requests).toEqual([]);
  });
});
