/** Integration tests for GET /api/analytics/principals: people without a request are added to it. */
import { describe, expect, it, vi } from 'vitest';
import { http, HttpResponse } from 'msw';
import { NextRequest } from 'next/server';
import { server } from '@keelgate/test-utils';

vi.mock('@keelgate/server/config', () => ({
  config: { inferenceGatewayUrl: 'http://test-gateway' },
}));

vi.mock('@keelgate/server/session', () => ({
  getSession: vi.fn().mockResolvedValue({ accessToken: 'test-access-token' }),
  isSessionValid: vi.fn().mockReturnValue(true),
}));

vi.mock('../../../(dashboard)/model-gateway/_services/tokens-server', () => ({
  fetchAllTenantUsers: vi.fn().mockResolvedValue({
    ok: true,
    users: [
      { id: 'busy', email: 'busy@example.test', display_name: 'Busy' },
      { id: 'quiet', email: 'quiet@example.test', display_name: 'Quiet' },
    ],
  }),
}));

import { GET } from './route';

async function order(query: string): Promise<string[]> {
  server.use(
    http.get('http://test-gateway/analytics/principals', () =>
      HttpResponse.json({
        data: [{ principal_id: 'busy', last_active_at: '2026-07-01T00:00:00Z' }],
        total: 1,
        page: 1,
        limit: 20,
      }),
    ),
  );
  const res = await GET(new NextRequest(`http://localhost/api/analytics/principals${query}`));
  const body = (await res.json()) as { data: { principal_id: string }[] };
  return body.data.map((row) => row.principal_id);
}

describe('GET /api/analytics/principals', () => {
  it('puts a person without a request where the oldest belongs in each order', async () => {
    expect(await order('?sort_by=last_active&order=desc')).toEqual(['busy', 'quiet']);
    expect(await order('?sort_by=last_active&order=asc')).toEqual(['quiet', 'busy']);
    expect(await order('')).toEqual(['busy', 'quiet']);
  });
});
