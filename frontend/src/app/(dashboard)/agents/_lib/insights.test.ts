import { describe, expect, it } from 'vitest';
import type { AgentInsightsResponse } from '@keelgate/shared/api';
import { toBudgetRows, toPeriodData, trendLabel } from './insights';

const win = (cadence: 'weekly' | 'monthly', limit_usd: number, spend_usd: number) => ({
  cadence,
  limit_usd,
  spend_usd,
  resets_at: '2026-10-05T00:00:00Z',
});

describe('toBudgetRows', () => {
  it('keeps every window and every agent, the closest to a limit first', () => {
    const rows = toBudgetRows(
      [
        { agent_slug: 'coder', per_run_limit_usd: 5, windows: [win('monthly', 100, 40)] },
        { agent_slug: 'triage', windows: [win('weekly', 20, 3), win('monthly', 80, 70)] },
        { agent_slug: 'notes', windows: [win('monthly', 10, 9)] },
      ],
      [
        { slug: 'coder', name: 'Coder' },
        { slug: 'triage', name: 'Triage Bot' },
        { slug: 'notes', name: 'Notes' },
      ],
    );
    expect(rows.map((r) => r.name)).toEqual(['Notes', 'Triage Bot', 'Coder']);
    expect(rows[1]?.windows.map((w) => [w.cadence, w.limit, w.spent])).toEqual([
      ['weekly', 20, 3],
      ['monthly', 80, 70],
    ]);
    expect(rows[2]?.perRunLimit).toBe(5);
  });
});

describe('toPeriodData', () => {
  it('keys usage by agent and reads the model split and the trend', () => {
    const response: AgentInsightsResponse = {
      period: '30d',
      time_zone: 'UTC',
      usage: [
        {
          agent_slug: 'coder',
          prompt_tokens: 1,
          completion_tokens: 2,
          cache_read_tokens: 0,
          cache_creation_tokens: 0,
          total_tokens: 3,
          estimated_cost_usd: 1.5,
        },
      ],
      total_cost_usd: 1.5,
      previous_total_usd: 1,
      models: [{ model_id: 'm1', estimated_cost_usd: 1.5 }],
      trend: [{ start: '2026-09-04T00:00:00Z', end: '2026-09-07T00:00:00Z', cost_usd: 1.5 }],
    };
    const data = toPeriodData('30d', response);
    expect(data.usage['coder']?.estimated_cost_usd).toBe(1.5);
    expect(data.models).toEqual([{ name: 'm1', cost: 1.5 }]);
    expect(data.trend).toEqual({ labels: ['Sep 4–6'], values: [1.5] });
    expect(data.previousTotal).toBe(1);
  });
});

describe('trendLabel', () => {
  const zone = 'Asia/Ho_Chi_Minh';

  it('names a day of the last 7 after itself where the reader is', () => {
    // Thursday, December 24 from its midnight at UTC+7 until 19:43.
    const today = { start: '2026-12-23T17:00:00Z', end: '2026-12-24T12:43:00Z' };
    expect(trendLabel('7d', today, zone)).toBe('Thu');
  });

  it('names the first and last day of a longer bucket, today included', () => {
    const last = { start: '2026-12-21T17:00:00Z', end: '2026-12-24T12:43:00Z' };
    expect(trendLabel('30d', last, zone)).toBe('Dec 22–24');
    const overMonths = { start: '2026-11-28T17:00:00Z', end: '2026-12-04T17:00:00Z' };
    expect(trendLabel('90d', overMonths, zone)).toBe('Nov 29–Dec 4');
  });

  it('reads the clock of the last 24 hours in the same zone', () => {
    const bucket = { start: '2026-12-24T02:00:00Z', end: '2026-12-24T05:00:00Z' };
    expect(trendLabel('24h', bucket, zone)).toBe('09:00');
  });
});
