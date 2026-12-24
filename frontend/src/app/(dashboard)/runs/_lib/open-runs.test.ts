import { describe, expect, it } from 'vitest';
import type { RunState, RunWithAttribution } from '@keelgate/shared/api';
import { openRuns } from './open-runs';

const run = (id: string, state: RunState, updated: string, created = updated) =>
  ({
    id,
    state,
    created_at: `2026-12-24T${created}:00Z`,
    updated_at: `2026-12-24T${updated}:00Z`,
  }) as RunWithAttribution;
const ids = (runs: RunWithAttribution[]) => runs.map((r) => r.id);

describe('openRuns', () => {
  it('puts waiting runs first, then the newest', () => {
    const read = [
      run('a', 'active', '10:00'),
      run('b', 'active', '11:00'),
      run('w', 'idle', '09:00'),
    ];
    expect(ids(openRuns(read, []))).toEqual(['w', 'b', 'a']);
  });

  it('lets a run go once the feed says that it ended', () => {
    const read = [run('a', 'active', '10:00')];
    expect(openRuns(read, [run('a', 'completed', '10:05')])).toEqual([]);
  });

  it('keeps the read copy when the feed holds an older one', () => {
    const read = [run('a', 'idle', '10:05')];
    expect(openRuns(read, [run('a', 'active', '10:00')])[0]!.state).toBe('idle');
  });

  it('takes a new run from the feed before it was read', () => {
    expect(ids(openRuns([], [run('n', 'pending', '10:00'), run('x', 'failed', '10:00')]))).toEqual([
      'n',
    ]);
  });
});
