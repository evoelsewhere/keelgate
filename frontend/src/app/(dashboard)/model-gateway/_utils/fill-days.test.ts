import { describe, expect, it } from 'vitest';
import { fillDays, utcDay } from './fill-days';
import type { AnalyticsBucket } from '../_types';

/** A day with 10 requests; the gateway sends none for a day without. */
const bucket = (date: string): AnalyticsBucket => ({
  date,
  requests: 10,
  successful_requests: 9,
  failed_requests: 1,
  prompt_tokens: 100,
  completion_tokens: 20,
  cache_read_tokens: 30,
  cache_creation_tokens: 5,
  estimated_cost_usd: 1,
  p50_latency_ms: 800,
  p95_latency_ms: 2000,
  p99_latency_ms: 3000,
});

const dates = (buckets: { date: string }[]) => buckets.map((b) => b.date);

describe('fillDays', () => {
  it('adds a quiet weekend as two empty days, with no latency to draw', () => {
    // 2026-12-18 is a Friday.
    const filled = fillDays(
      [bucket('2026-12-18'), bucket('2026-12-21')],
      '2026-12-18',
      '2026-12-21',
    );
    expect(dates(filled)).toEqual(['2026-12-18', '2026-12-19', '2026-12-20', '2026-12-21']);
    expect(filled[1]).toMatchObject({
      requests: 0,
      failed_requests: 0,
      estimated_cost_usd: 0,
      p50_latency_ms: null,
      p95_latency_ms: null,
      p99_latency_ms: null,
    });
    expect(filled[3]).toEqual(bucket('2026-12-21'));
  });

  it('puts the days before a new tenant in as empty days', () => {
    const filled = fillDays(
      [bucket('2026-12-20'), bucket('2026-12-21')],
      '2026-12-15',
      '2026-12-21',
    );
    expect(filled).toHaveLength(7);
    expect(filled.filter((b) => b.requests > 0)).toHaveLength(2);
  });

  it('gives every day of the span for an empty list', () => {
    const filled = fillDays([], '2026-02-27', '2026-03-02');
    expect(dates(filled)).toEqual(['2026-02-27', '2026-02-28', '2026-03-01', '2026-03-02']);
  });

  it('steps by week from the Monday the gateway cuts weeks at', () => {
    const filled = fillDays([bucket('2026-12-07')], '2026-11-25', '2026-12-23', 'weekly');
    expect(dates(filled)).toEqual([
      '2026-11-23',
      '2026-11-30',
      '2026-12-07',
      '2026-12-14',
      '2026-12-21',
    ]);
  });

  it('steps by month from its first day', () => {
    const filled = fillDays([], '2026-10-15', '2027-01-02', 'monthly');
    expect(dates(filled)).toEqual(['2026-10-01', '2026-11-01', '2026-12-01', '2027-01-01']);
  });

  it('keeps a bucket the server dated outside the span, as when the clocks differ', () => {
    const filled = fillDays([bucket('2026-12-24')], '2026-12-22', '2026-12-23');
    expect(dates(filled)).toEqual(['2026-12-22', '2026-12-23', '2026-12-24']);
  });
});

describe('utcDay', () => {
  it('names the UTC day of an instant', () => {
    expect(utcDay(Date.parse('2026-12-23T23:59:00Z'))).toBe('2026-12-23');
  });
});
