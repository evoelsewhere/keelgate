/** Runs and an address for the shell's tests. */
import type { RunState, RunWithAttribution } from '@keelgate/shared/api';

export const minutesAgo = (minutes: number) =>
  new Date(Date.now() - minutes * 60_000).toISOString();

export function openRun(
  id: string,
  state: RunState,
  over: Partial<RunWithAttribution> = {},
): RunWithAttribution {
  return {
    id,
    tenant_id: 't-1',
    agent_type_id: 'at-1',
    agent_slug: 'builder',
    agent_name: 'Builder',
    state,
    instance_id: '',
    created_by: 'u-1',
    started_at: minutesAgo(11),
    completed_at: null,
    created_at: minutesAgo(12),
    updated_at: minutesAgo(4),
    summary: `Task ${id}`,
    ...over,
  };
}
