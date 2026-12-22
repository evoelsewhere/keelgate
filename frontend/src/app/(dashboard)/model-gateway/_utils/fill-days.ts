/**
 * The gateway groups usage by UTC day, week or month and sends no row for one without requests.
 * A chart or a sum over its rows alone would join days that are not next to each other.
 */
import type { AnalyticsBucket, AnalyticsGranularity } from '../_types';

/** A bucket of the full span. A span without requests has no latency, so its points stay empty. */
export type FilledBucket = Omit<
  AnalyticsBucket,
  'p50_latency_ms' | 'p95_latency_ms' | 'p99_latency_ms'
> & {
  p50_latency_ms: number | null;
  p95_latency_ms: number | null;
  p99_latency_ms: number | null;
};

const DAY_MS = 86_400_000;

/** "2026-12-23": the UTC day of an instant, as the gateway names its buckets. */
export function utcDay(at: number): string {
  return new Date(at).toISOString().slice(0, 10);
}

/** The first day of the day, week (from Monday) or month that holds `day`. */
function startOf(day: string, granularity: AnalyticsGranularity): Date {
  const at = new Date(`${day}T00:00:00Z`);
  if (granularity === 'weekly') at.setUTCDate(at.getUTCDate() - ((at.getUTCDay() + 6) % 7));
  if (granularity === 'monthly') at.setUTCDate(1);
  return at;
}

function next(at: Date, granularity: AnalyticsGranularity): Date {
  if (granularity === 'monthly') {
    return new Date(Date.UTC(at.getUTCFullYear(), at.getUTCMonth() + 1, 1));
  }
  return new Date(at.getTime() + (granularity === 'weekly' ? 7 : 1) * DAY_MS);
}

function empty(date: string): FilledBucket {
  return {
    date,
    requests: 0,
    successful_requests: 0,
    failed_requests: 0,
    prompt_tokens: 0,
    completion_tokens: 0,
    cache_read_tokens: 0,
    cache_creation_tokens: 0,
    estimated_cost_usd: 0,
    p50_latency_ms: null,
    p95_latency_ms: null,
    p99_latency_ms: null,
  };
}

/**
 * One bucket for each day, week or month from `from` to `to`, both UTC days, with empty ones where
 * the gateway sent none. A bucket dated outside the span widens it rather than being dropped.
 */
export function fillDays(
  buckets: AnalyticsBucket[],
  from: string,
  to: string,
  granularity: AnalyticsGranularity = 'daily',
): FilledBucket[] {
  const sent = new Map(buckets.map((b) => [b.date, b]));
  const days = [...sent.keys()].sort();
  const first = days[0] !== undefined && days[0] < from ? days[0] : from;
  const newest = days[days.length - 1];
  const last = newest !== undefined && newest > to ? newest : to;

  const filled: FilledBucket[] = [];
  for (let at = startOf(first, granularity); utcDay(at.getTime()) <= last;) {
    const date = utcDay(at.getTime());
    filled.push(sent.get(date) ?? empty(date));
    at = next(at, granularity);
  }
  return filled;
}
