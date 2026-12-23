import 'server-only';

import type { McpCatalogTool } from '@keelgate/shared/api';
import type { McpServerItem } from '@keelgate/shared/console-items';
import { ApiError } from '@keelgate/server/api-error';
import { listMcpServerItems } from '@keelgate/server/console-items';
import { listMcpServers, listMcpTools } from '@keelgate/server/mcp-client';
import { loadErrorMessage } from '@keelgate/lib/load-error';
import type { McpServerRow } from '../_types';

export type McpServersResult =
  { ok: true; servers: McpServerRow[]; apiAuthoring: boolean } | { ok: false; message: string };

export type McpToolsResult =
  | { ok: true; server: McpServerRow | null; tools: McpCatalogTool[]; apiAuthoring: boolean }
  | { ok: false; message: string };

/**
 * Who manages each server. Only a platform admin may read this, and the lists
 * work without it, so any failure reads as "nothing known".
 */
async function loadItems(accessToken: string) {
  try {
    return await listMcpServerItems(accessToken);
  } catch {
    return { items: [] as McpServerItem[], apiAuthoring: false };
  }
}

/** A console server the gateway has not read yet. */
function unread(item: McpServerItem): McpServerRow {
  return {
    name: item.name,
    display_name: item.display_name || item.name,
    description: '',
    transport: '',
    caller_identity: 'none',
    endpoint: item.endpoint,
    global: false,
    tool_count: 0,
    domains: [],
    last_synced: '',
    status: 'unknown',
    item,
  };
}

function withItems(servers: McpServerRow[], items: McpServerItem[]): McpServerRow[] {
  const byName = new Map(items.map((item) => [item.name, item]));
  const rows = servers.map((server) => {
    const item = byName.get(server.name);
    byName.delete(server.name);
    return item ? { ...server, item } : server;
  });
  // What is left and belongs to the console was added a moment ago.
  return [...rows, ...[...byName.values()].filter((i) => i.managed_by === 'console').map(unread)];
}

/** Loads the MCP servers visible to the tenant for the top-level list. */
export async function fetchMcpServers(accessToken: string): Promise<McpServersResult> {
  try {
    const [servers, items] = await Promise.all([
      listMcpServers(accessToken),
      loadItems(accessToken),
    ]);
    return {
      ok: true,
      servers: withItems(servers, items.items),
      apiAuthoring: items.apiAuthoring,
    };
  } catch (err) {
    const status = err instanceof ApiError ? err.status : 0;
    return { ok: false, message: loadErrorMessage(status, 'MCP servers') };
  }
}

/**
 * Loads the data for one server's detail: its metadata (from the servers list)
 * and the full tool catalog (grouped by domain in the component).
 */
export async function fetchServerDetail(
  accessToken: string,
  serverSlug: string,
): Promise<McpToolsResult> {
  try {
    const [servers, tools, items] = await Promise.all([
      listMcpServers(accessToken),
      listMcpTools(accessToken),
      loadItems(accessToken),
    ]);
    const server = withItems(servers, items.items).find((s) => s.name === serverSlug) ?? null;
    return { ok: true, server, tools, apiAuthoring: items.apiAuthoring };
  } catch {
    return { ok: false, message: 'Failed to load the MCP server' };
  }
}
