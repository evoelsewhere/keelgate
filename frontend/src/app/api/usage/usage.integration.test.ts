/** Integration tests for GET /api/usage. The gateway decides whose requests the caller gets. */
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { http, HttpResponse } from 'msw';
import { NextRequest } from 'next/server';
import { server } from '@keelgate/test-utils';

vi.mock('@keelgate/server/config', () => ({
  config: {
    inferenceGatewayUrl: 'http://test-gateway',
    identityServiceUrl: 'http://test-identity',
  },
}));

vi.mock('@keelgate/server/session', () => ({
  getSession: vi.fn(),
  isSessionValid: vi.fn().mockReturnValue(true),
}));

vi.mock('../../(dashboard)/model-gateway/_services/tokens-server', () => ({
  listPATsFromIdentity: vi.fn().mockResolvedValue({ ok: true, tokens: [] }),
}));

import { GET } from './route';
import { getSession } from '@keelgate/server/session';

beforeEach(() => {
  vi.mocked(getSession).mockResolvedValue({ accessToken: 'test-access-token' } as never);
});

describe('GET /api/usage', () => {
  it('asks for the tenant’s failed requests of one agent and passes on whose it got', async () => {
    let asked = '';
    server.use(
      http.get('http://test-gateway/usage', ({ request }) => {
        asked = new URL(request.url).search;
        return HttpResponse.json({
          data: [],
          has_next_page: false,
          next_cursor: null,
          limit: 20,
          scope: 'personal',
        });
      }),
    );
    const res = await GET(new NextRequest('http://localhost/api/usage?agent=coder&status=failed'));
    expect(asked).toBe('?scope=tenant&agent_slug=coder&status=failed');
    expect(await res.json()).toMatchObject({ records: [], scope: 'personal' });
  });
});
