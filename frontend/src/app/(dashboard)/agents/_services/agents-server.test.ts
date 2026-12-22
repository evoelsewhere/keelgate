import { describe, expect, it, vi } from 'vitest';

vi.mock('server-only', () => ({}));
const stats = vi.hoisted(() => ({ fetch: vi.fn() }));
vi.mock('@keelgate/server/agents-client', () => ({
  agentsClient: () => ({ get: vi.fn().mockResolvedValue({ agent_types: [] }) }),
  fetchTenantRunStats: stats.fetch,
}));

import { fetchAgentsFromBFF } from './agents-server';

describe('fetchAgentsFromBFF', () => {
  it('returns the agents even when the run stats cannot be read', async () => {
    stats.fetch.mockRejectedValue(new Error('down'));
    const result = await fetchAgentsFromBFF('token', 't-1');
    expect(result.agentTypes).toEqual({ ok: true, data: [] });
    expect(result.runStats).toBeNull();
  });
});
