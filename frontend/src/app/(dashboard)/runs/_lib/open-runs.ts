// The runs in progress: those that wait for a reply or run. They have a request of their own,
// because the feed is paged by time and one page need not hold them all.

import type { RunState, RunWithAttribution } from '@keelgate/shared/api';
import { keepHandoffs } from './handoffs';

export const OPEN_STATES: readonly RunState[] = [
  'idle',
  'pending',
  'starting',
  'active',
  'completing',
];

export const isOpen = (run: Pick<RunWithAttribution, 'state'>) => OPEN_STATES.includes(run.state);

const updated = (run: RunWithAttribution) => Date.parse(run.updated_at) || 0;

/**
 * The open runs of what was read and of the feed's page, each in its newest copy, so a run that
 * ended on the live stream leaves. Waiting runs come first, then the newest.
 */
export function openRuns(
  read: readonly RunWithAttribution[],
  feed: readonly RunWithAttribution[],
): RunWithAttribution[] {
  const byId = new Map(read.map((run) => [run.id, run]));
  for (const run of feed) {
    const known = byId.get(run.id);
    if (!known) byId.set(run.id, run);
    else if (updated(run) >= updated(known)) byId.set(run.id, keepHandoffs(run, known));
  }
  return [...byId.values()]
    .filter(isOpen)
    .sort(
      (a, b) =>
        Number(b.state === 'idle') - Number(a.state === 'idle') ||
        Date.parse(b.created_at) - Date.parse(a.created_at),
    );
}
