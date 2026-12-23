/** @tier 3 — mcp-gateway-scoped. What the list and the server page say about a server. */
import { relativeTime } from '@keelgate/lib/relative-time';
import type { McpServer } from '../_types';

export interface Health {
  label: 'Healthy' | 'Stale' | 'Unknown';
  dot: 'healthy' | 'degraded' | 'idle';
  /** When it was last read, or why nothing is known. */
  detail: string;
}

/**
 * The control plane calls a server healthy when it was read in the last 15 minutes, stale when it
 * has not been since, and unknown while it has never been read or has no tools.
 */
export function healthOf(
  { status, last_synced }: Pick<McpServer, 'status' | 'last_synced'>,
  now: number,
): Health {
  const read = last_synced ? `Last read ${relativeTime(last_synced, now)}` : null;
  if (status === 'healthy') return { label: 'Healthy', dot: 'healthy', detail: read ?? '' };
  if (status === 'stale') {
    return { label: 'Stale', dot: 'degraded', detail: read ?? '' };
  }
  return { label: 'Unknown', dot: 'idle', detail: read ? 'No tools yet' : 'Never read' };
}

export const needsAttention = (s: Pick<McpServer, 'status'>): boolean => s.status !== 'healthy';

/** A server that is given the caller's token acts as the caller; any other, as itself. */
export const actsAs = (s: Pick<McpServer, 'caller_identity'>): 'You' | 'Itself' =>
  s.caller_identity === 'forward' ? 'You' : 'Itself';

export const toolCount = (n: number): string =>
  `${n.toLocaleString('en-US')} ${n === 1 ? 'tool' : 'tools'}`;
