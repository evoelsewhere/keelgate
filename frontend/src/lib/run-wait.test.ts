import { describe, expect, it } from 'vitest';
import type { QueuedRun } from '@keelgate/shared/api';
import { waitWords } from './run-wait';

const GIB = 2 ** 30;
const agent = (name: string) => ({ id: name, slug: name.toLowerCase(), name });
const wait = (over: Partial<QueuedRun>): QueuedRun => ({
  run_id: 'run-1',
  agent: agent('Builder'),
  reason: 'turn',
  since: '2026-12-25T10:00:00Z',
  ...over,
});
const words = (over: Partial<QueuedRun>) => waitWords(wait(over), () => '14:32');

describe('waitWords', () => {
  const memory = { reason: 'memory' as const, needed_bytes: 5.6 * GIB, free_bytes: 1.6 * GIB };

  it('says what is needed and free, who holds the rest, and the place', () => {
    expect(words({ ...memory, held_by: [agent('Builder')], place: 2 })).toBe(
      'Waiting for memory: needs 5.6 GB, 1.6 GB are free. Builder holds the rest. Second in line. A smaller run may start first.',
    );
  });

  it('names no work of others and says that it is there', () => {
    expect(words({ ...memory, held_by_others: true, others_ahead: true, place: 1 })).toContain(
      'Other work on this host holds the rest. First in line, after other work on this host.',
    );
    const many = ['Builder', 'Reviewer', 'Planner', 'Tester'].map(agent);
    expect(words({ ...memory, held_by: many, held_by_others: true })).toContain(
      'Builder, Reviewer, 2 more agents and other work on this host hold the rest.',
    );
  });

  it('leaves out who holds memory when nothing is known of it', () => {
    expect(words({ ...memory, free_bytes: undefined })).toBe(
      'Waiting for memory: needs 5.6 GB, 0 MB are free.',
    );
  });

  it.each([
    [
      { reason: 'agent_limit', running: 2, limit: 2, place: 7 },
      'Waiting for Builder: 2 of 2 runs are at work. Number 7 in line.',
    ],
    [
      { reason: 'agent_limit', running: 1, limit: 1 },
      'Waiting for Builder: 1 of 1 run is at work.',
    ],
    [
      { reason: 'agent_limit', limit: 1, place: 2 },
      'Waiting for Builder: an earlier run of it goes first. Second in line.',
    ],
    [{ reason: 'agent_full' }, 'Waiting for room at Builder: its containers are full.'],
    [{ reason: 'container' }, 'Waiting for a container for Builder to start.'],
    [{ reason: 'agent_setup' }, 'Waiting for Builder, which is still being set up.'],
    [{ reason: 'retry', failures: 1 }, 'The start failed once.'],
    [
      { reason: 'retry', failures: 3, retry_at: 'x' },
      'The start failed 3 times. The next try is at 14:32.',
    ],
    [
      { reason: 'paused', pause_reason: 'deployment of 1.4.', place: 2 },
      'Waiting for the pause to end: deployment of 1.4. Second in line.',
    ],
    [{ reason: 'turn', place: 1 }, 'Waiting for its turn. First in line.'],
    [{ reason: 'something_new' }, 'Waiting in the queue.'],
  ] as [Partial<QueuedRun>, string][])('%o', (over, text) => {
    expect(words(over)).toBe(text);
  });
});
