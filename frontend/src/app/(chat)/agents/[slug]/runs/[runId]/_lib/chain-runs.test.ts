import { describe, expect, it } from 'vitest';
import type { RunWithAttribution } from '@keelgate/shared/api';
import { chainRunsOf, chainTotalOf } from './chain-runs';

const run = (id: string, created: string, over: Partial<RunWithAttribution> = {}) =>
  ({
    id,
    created_at: created,
    state: 'completed',
    agent_slug: 'builder',
    agent_name: 'Builder',
    ...over,
  }) as RunWithAttribution;

describe('chainRunsOf', () => {
  it('keeps the order the API returns and marks the open run', () => {
    const got = chainRunsOf(
      [
        run('a', '2026-10-14T08:05:00Z'),
        run('b', '2026-10-14T08:10:00Z'),
        run('c', '2026-10-14T08:20:00Z'),
      ],
      'b',
    );
    expect(got.map((r) => [r.id, r.current])).toEqual([
      ['a', false],
      ['b', true],
      ['c', false],
    ]);
  });

  it("names a run by its agent, then its slug, then its id, and links to the agent's page", () => {
    const got = chainRunsOf(
      [
        run('1', '2026-10-14T08:00:00Z'),
        run('2', '2026-10-14T08:01:00Z', { agent_name: '' }),
        run('3f2c9a10-5b7e', '2026-10-14T08:02:00Z', { agent_name: '', agent_slug: '' }),
      ],
      'x',
    );
    expect(got.map((r) => r.label)).toEqual(['Builder', 'builder', 'Run 3f2c9a10']);
    expect(got[0].slug).toBe('builder');
  });

  it('marks a failed run', () => {
    const got = chainRunsOf([run('a', '2026-10-14T08:00:00Z', { state: 'failed' })], 'x');
    expect(got[0].failed).toBe(true);
  });

  it('counts a starting or active run as running', () => {
    const got = chainRunsOf(
      [
        run('a', '2026-10-14T08:00:00Z', { state: 'starting' }),
        run('b', '2026-10-14T08:01:00Z', { state: 'active' }),
        run('c', '2026-10-14T08:02:00Z', { state: 'idle' }),
      ],
      'x',
    );
    expect(got.map((r) => r.running)).toEqual([true, true, false]);
  });
});

describe('cost of a chain', () => {
  const usage = (cost_usd: number) => ({
    cost_usd,
    input_tokens: 1,
    output_tokens: 1,
    request_count: 1,
  });

  it('gives each run its cost, also one still at work, and none when the server does not say', () => {
    const got = chainRunsOf(
      [
        run('a', '2026-10-14T08:00:00Z', { usage: usage(12.4) }),
        run('b', '2026-10-14T08:01:00Z', { state: 'active', usage: usage(0) }),
        run('c', '2026-10-14T08:02:00Z'),
      ],
      'a',
    );
    expect(got.map((r) => r.cost)).toEqual(['$12.40', '$0.00', null]);
  });

  it('sums what the API summed, and says when runs are hidden', () => {
    expect(chainTotalOf({ cost_usd: 12.4, runs: 6, others_hidden: false })).toEqual({
      words: '6 runs, $12.40',
      note: null,
    });
    expect(chainTotalOf({ cost_usd: 1.5, runs: 1, others_hidden: true })).toEqual({
      words: '1 run, $1.50',
      note: 'Of the runs you may see. Others are hidden.',
    });
  });

  it('has no total for a run on its own or from an older server', () => {
    expect(chainTotalOf({ cost_usd: 1.5, runs: 1, others_hidden: false })).toBeNull();
    expect(chainTotalOf(undefined)).toBeNull();
  });
});

describe('what became of a run of the chain', () => {
  const NOW = Date.parse('2026-10-14T10:00:00Z');
  const of = (state: RunWithAttribution['state'], over: Partial<RunWithAttribution> = {}) =>
    chainRunsOf([run('a', '2026-10-14T08:00:00Z', { state, ...over })], 'x', NOW)[0]!;

  it('says it in words, and marks a run that was cut short', () => {
    expect(of('completed').outcome).toEqual({ words: 'Completed', tone: 'good', cut: false });
    expect(of('failed').outcome).toMatchObject({ words: 'Failed', cut: true });
    expect(of('budget_exhausted').outcome).toMatchObject({ words: 'Budget spent', cut: true });
    expect(of('terminated').outcome).toMatchObject({ words: 'Stopped', cut: true });
    expect(of('idle').outcome).toMatchObject({ words: 'Waiting', cut: false });
  });

  it('counts a run to its end, one at work to now, and one that waits to its last work', () => {
    const minutes = (r: { spanMs: number | null }) => r.spanMs && r.spanMs / 60_000;
    expect(minutes(of('completed', { completed_at: '2026-10-14T08:24:00Z' }))).toBe(24);
    expect(minutes(of('active'))).toBe(120);
    expect(minutes(of('idle', { updated_at: '2026-10-14T08:30:00Z' }))).toBe(30);
    expect(of('pending').spanMs).toBeNull();
  });

  it('adds up what the runs took', () => {
    const runs = [of('completed', { completed_at: '2026-10-14T09:09:00Z' }), of('active')];
    expect(chainTotalOf({ cost_usd: 1.35, runs: 2, others_hidden: false }, runs)?.words).toBe(
      '2 runs, 3h 09m, $1.35',
    );
  });
});
