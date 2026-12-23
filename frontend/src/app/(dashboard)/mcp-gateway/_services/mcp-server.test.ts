import { beforeEach, describe, expect, it, vi } from 'vitest';
import { ApiError } from '@keelgate/server/api-error';

const mocks = vi.hoisted(() => ({
  listMcpServers: vi.fn(),
  listMcpTools: vi.fn(),
  listMcpServerItems: vi.fn(),
}));
vi.mock('@keelgate/server/mcp-client', () => mocks);
vi.mock('@keelgate/server/console-items', () => mocks);

import { MOCK_SERVERS, CONSOLE_SERVER_ITEM } from '../_components/mcp-mock-data';
import { fetchMcpServers } from './mcp-server';

beforeEach(() => mocks.listMcpServers.mockResolvedValue(MOCK_SERVERS));

describe('fetchMcpServers', () => {
  it('keeps the gateway list for a person who may not read the management list', async () => {
    mocks.listMcpServerItems.mockRejectedValue(new ApiError(403, 'forbidden', 'forbidden'));
    expect(await fetchMcpServers('token')).toEqual({
      ok: true,
      servers: MOCK_SERVERS,
      apiAuthoring: false,
    });
  });

  it('adds a console server the gateway has not read yet', async () => {
    mocks.listMcpServerItems.mockResolvedValue({
      items: [{ ...CONSOLE_SERVER_ITEM, state: 'connecting' }],
      apiAuthoring: true,
    });
    const result = await fetchMcpServers('token');
    expect(result.ok && result.servers.at(-1)).toMatchObject({
      name: 'tracker',
      tool_count: 0,
      status: 'unknown',
      item: { state: 'connecting' },
    });
  });
});
