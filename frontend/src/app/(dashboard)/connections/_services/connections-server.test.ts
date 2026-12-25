import { beforeEach, describe, expect, it, vi } from 'vitest';
import { ApiError } from '@keelgate/server/api-error';

const listConnectionItems = vi.hoisted(() => vi.fn());
const agentsGet = vi.hoisted(() => vi.fn());

vi.mock('@keelgate/server/client', async () => ({
  ApiError: (await import('@keelgate/server/api-error')).ApiError,
}));
vi.mock('@keelgate/server/console-items', () => ({ listConnectionItems }));
vi.mock('@keelgate/server/agents-client', () => ({ agentsClient: () => ({ get: agentsGet }) }));

import { fetchConnections } from './connections-server';

describe('fetchConnections', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    agentsGet.mockResolvedValue({ agent_types: [] });
  });

  it('reports a refused catalog as no access', async () => {
    listConnectionItems.mockRejectedValue(new ApiError(403, 'forbidden', 'forbidden'));
    expect(await fetchConnections('token', 't-1')).toEqual({
      ok: false,
      message: 'You do not have access to connections.',
    });
  });

  it('reports an outage as one, not as a tenant with no connections', async () => {
    listConnectionItems.mockRejectedValue(new ApiError(502, 'UPSTREAM_ERROR', 'down'));
    expect(await fetchConnections('token', 't-1')).toMatchObject({ ok: false });
    listConnectionItems.mockRejectedValue(new TypeError('fetch failed'));
    expect(await fetchConnections('token', 't-1')).toMatchObject({ ok: false });
  });
});
