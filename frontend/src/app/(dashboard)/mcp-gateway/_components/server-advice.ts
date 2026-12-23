/** @tier 3 — mcp-gateway-scoped. What a server that is not healthy means for the caller. */
import type { McpServer } from '../_types';
import type { Health } from './server-words';

/** What a call runs into, and what to do about it. Null for a healthy server. */
export function adviceFor(
  server: Pick<McpServer, 'status' | 'last_synced' | 'tool_count'>,
  health: Health,
): string | null {
  if (server.status === 'healthy') return null;
  if (server.status === 'stale') {
    return `The gateway has not read this server lately (${health.detail.toLowerCase()}), so a tool here may be gone or a call may fail. Ask an admin to check that the server is running.`;
  }
  return server.last_synced
    ? 'The server reports no tools, so nothing on it can be granted or called. Ask an admin to check what it serves.'
    : 'The gateway has never read this server, so nothing on it can be granted or called. Ask an admin to check its endpoint and credential.';
}
