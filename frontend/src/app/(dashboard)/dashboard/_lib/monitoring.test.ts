import { describe, expect, it } from 'vitest';
import type { AgentActivity, Environment, QueuedRun, Trigger } from '@keelgate/shared/api';
import {
  changeWords,
  deliveryBuckets,
  errorRate,
  failingSince,
  partName,
  partState,
  percent,
  queueGroups,
  queueTitle,
  sandboxRows,
  successRate,
} from './monitoring';

describe('changeWords', () => {
  it.each([
    [148, 120, 'up 23%'],
    [90, 120, 'down 25%'],
    [120, 120, 'no change'],
    [5, 0, null],
    [5, undefined, null],
  ])('%s after %s is %s', (now, before, words) => {
    expect(changeWords(now, before)).toBe(words);
  });
});

describe('rates', () => {
  it('keeps a small share from reading as none', () => {
    expect([percent(0), percent(0.004), percent(0.031), percent(0.936), percent(1)]).toEqual([
      '0%',
      '0.4%',
      '3.1%',
      '94%',
      '100%',
    ]);
  });

  it('has no error rate without a call', () => {
    const none = { requests: 0, failed: 0, p95_latency_ms: null, cache_hit_rate: null };
    expect(errorRate(none)).toBeNull();
    expect(errorRate({ ...none, requests: 4, failed: 1 })).toBe(0.25);
  });

  it('counts a run stopped at its budget as not completed', () => {
    const a = { completed: 3, failed: 0, budget_exhausted: 1 } as AgentActivity;
    expect(successRate(a)).toBe(0.75);
  });
});

const queued = (id: string, agent: string, reason: string, since: string): QueuedRun =>
  ({
    run_id: id,
    agent: { id: agent, slug: agent, name: agent.toUpperCase() },
    reason,
    since: `2026-12-20T${since}:00Z`,
  }) as QueuedRun;

describe('queueGroups', () => {
  it('puts what waits for the same together, with the longest wait', () => {
    const groups = queueGroups([
      queued('1', 'a', 'memory', '10:05'),
      queued('2', 'a', 'agent_limit', '10:00'),
      queued('3', 'b', 'memory', '10:01'),
      queued('4', 'b', 'agent_limit', '10:03'),
    ]);
    expect(groups.map((g) => [g.key, g.runs.map((r) => r.run_id)])).toEqual([
      ['memory', ['1', '3']],
      ['agent_limit:a', ['2']],
      ['agent_limit:b', ['4']],
    ]);
    expect(groups[0]!.since).toBe(Date.parse('2026-12-20T10:01:00Z'));
    expect(groups.map(queueTitle)).toEqual([
      '2 runs wait for memory',
      '1 run of A waits for its limit',
      '1 run of B waits for its limit',
    ]);
  });

  it('has words for a reason of a newer service', () => {
    expect(queueTitle(queueGroups([queued('1', 'a', 'stars', '10:00')])[0]!)).toBe(
      '1 run waits for its turn',
    );
  });
});

const bucket = (start: string, started: number, failed: number, other = 0) => ({
  start,
  started,
  failed,
  other,
});
const trigger = (buckets: ReturnType<typeof bucket>[]) => ({ stats: { buckets } }) as Trigger;

describe('deliveries', () => {
  it('sums the triggers slice by slice, oldest first', () => {
    expect(
      deliveryBuckets([
        trigger([bucket('2026-12-20T00:00:00Z', 1, 0, 2), bucket('2026-12-20T12:00:00Z', 1, 1)]),
        trigger([bucket('2026-12-20T12:00:00Z', 2, 0, 1)]),
        {} as Trigger,
      ]),
    ).toEqual([
      { start: '2026-12-20T00:00:00Z', started: 1, failed: 0, skipped: 2 },
      { start: '2026-12-20T12:00:00Z', started: 3, failed: 1, skipped: 1 },
    ]);
  });

  it('says a trigger fails when nothing started where it last tried', () => {
    expect(
      failingSince(trigger([bucket('a', 3, 0), bucket('b', 0, 2), bucket('c', 0, 0, 4)])),
    ).toBe('b');
    expect(failingSince(trigger([bucket('a', 0, 2), bucket('b', 1, 2)]))).toBeNull();
    expect(failingSince(trigger([]))).toBeNull();
    expect(failingSince({} as Trigger)).toBeNull();
  });
});

describe('sandboxRows', () => {
  const env = (id: string, rest: Partial<Environment>) =>
    ({
      id,
      name: id,
      slug: id,
      size: { cpu: '1', memory: '4Gi', disk: '5Gi' },
      ...rest,
    }) as Environment;
  const usage = (peak: number, oom = 0) => ({
    runs: 9,
    days: 30,
    peak_memory_bytes: peak * 2 ** 30,
    cpu_seconds: 1,
    out_of_memory_runs: oom,
    services: [],
  });

  it('lists those in trouble first and leaves out those with nothing measured', () => {
    const rows = sandboxRows([
      env('calm', { usage: usage(1) }),
      env('tight', { usage: usage(3.9) }),
      env('new', { failed_setups: 0 }),
      env('broken', { failed_setups: 2 }),
      env('small', { usage: usage(4, 3) }),
    ]);
    expect(rows.map((r) => r.id)).toEqual(['small', 'broken', 'tight', 'calm']);
    expect(rows[0]).toMatchObject({ limitBytes: 4 * 2 ** 30, outOfMemory: 3, failedSetups: null });
    expect(rows[1]!.peakBytes).toBeNull();
  });
});

describe('parts of the platform', () => {
  it('words each answer, and never claims that a part is down', () => {
    expect(partState({ id: 'x', status: 'up', latency_ms: 12 })).toEqual({
      tone: 'healthy',
      words: 'up, 12ms',
    });
    expect(partState({ id: 'x', status: 'up' }).words).toBe('up');
    expect(partState({ id: 'x', status: 'slow', latency_ms: 1240 }).words).toBe('slow, 1.2s');
    expect(partState({ id: 'x', status: 'not_ready', latency_ms: 3 }).words).toBe('not ready');
    expect(partState({ id: 'x', status: 'no_answer' }).words).toBe('no answer');
    expect([partName('models'), partName('new-part')]).toEqual(['Model gateway', 'new-part']);
  });
});
