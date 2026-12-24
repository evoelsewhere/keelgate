import { describe, expect, it } from 'vitest';
import { clockTime, groupByDay, stateWords, usedWords } from './run-days';

const NOW = Date.parse('2026-12-24T12:00:00Z');
const at = (createdAt: string) => ({ createdAt });

describe('groupByDay', () => {
  it('groups runs under the day they were created', () => {
    const days = groupByDay(
      [
        at('2026-12-24T09:00:00Z'),
        at('2026-12-24T01:00:00Z'),
        at('2026-12-23T23:00:00Z'),
        at('2026-12-21T10:00:00Z'),
        at('2025-12-24T10:00:00Z'),
      ],
      NOW,
      'UTC',
    );
    expect(days.map((d) => [d.label, d.runs.length])).toEqual([
      ['Today', 2],
      ['Yesterday', 1],
      ['Mon, Dec 21', 1],
      ['Wed, Dec 24, 2025', 1],
    ]);
  });

  it("takes the day from the reader's time zone", () => {
    const late = [at('2026-12-23T18:00:00Z')];
    expect(groupByDay(late, NOW, 'UTC')[0]!.label).toBe('Yesterday');
    expect(groupByDay(late, NOW, 'Asia/Ho_Chi_Minh')[0]!.label).toBe('Today');
    expect(clockTime('2026-12-23T18:05:00Z', 'Asia/Ho_Chi_Minh')).toBe('01:05');
  });
});

describe('stateWords', () => {
  const run = (state: string, completedAt: string | null = null) =>
    ({ state, startedAt: '2026-12-24T11:48:00Z', completedAt }) as Parameters<typeof stateWords>[0];

  it.each([
    ['active', null, 'Running for 12m'],
    ['idle', null, 'Waiting for a reply'],
    ['completed', '2026-12-24T11:52:12Z', 'Completed in 4m 12s'],
    ['failed', '2026-12-24T11:51:00Z', 'Failed after 3m'],
    ['budget_exhausted', '2026-12-24T11:51:00Z', 'Stopped at budget after 3m'],
  ])('says %s in words', (state, completedAt, words) => {
    expect(stateWords(run(state, completedAt), NOW)).toBe(words);
  });

  it('gives no time to a run that failed before it started', () => {
    expect(
      stateWords({ state: 'failed', startedAt: null, completedAt: '2026-12-24T11:51:00Z' }, NOW),
    ).toBe('Failed');
  });
});

describe('usedWords', () => {
  it('names only what is known', () => {
    expect(usedWords({ toolCalls: 18, costUsd: 0.324 })).toEqual(['18 tool calls', '$0.32']);
    expect(usedWords({ toolCalls: 1, costUsd: null })).toEqual(['1 tool call']);
    expect(usedWords({ toolCalls: null, costUsd: 0 })).toEqual([]);
  });
});
