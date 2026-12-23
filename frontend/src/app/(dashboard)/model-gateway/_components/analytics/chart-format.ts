/** @tier 3 — model-gateway-scoped. Number and label formats shared by the usage charts and cards. */
import { fmtCost, fmtUsd } from '@keelgate/utils';

const ISO_DAY = /^\d{4}-\d{2}-\d{2}$/;

/** "per day", "per week" or "per month": the size of a chart's points, for its title. */
export function perPoint(granularity: 'daily' | 'weekly' | 'monthly'): string {
  return { daily: 'per day', weekly: 'per week', monthly: 'per month' }[granularity];
}

/** A day bucket as "Dec 1"; any other bucket label (a week, a month) is shown as it is. */
export function fmtPeriodTick(period: string): string {
  if (!ISO_DAY.test(period)) return period;
  return new Date(`${period}T00:00:00Z`).toLocaleDateString('en-US', {
    month: 'short',
    day: 'numeric',
    timeZone: 'UTC',
  });
}

/** Aggregate spend: cents from a dollar up, four decimals below it, where cents would round away. */
export function fmtSpend(n: number): string {
  return n >= 1 ? fmtUsd(n) : fmtCost(n);
}

export function fmtUsdAxis(n: number): string {
  return `$${n.toFixed(Number.isInteger(n) ? 0 : 2)}`;
}

/** Up to two decimals and no trailing zeros: ticks that differ must not be rounded together. */
const trimmed = (n: number) => String(Number(n.toFixed(2)));

/** 1.25M, 340K, 12: the compact form of a count of tokens or requests. */
export function fmtCompact(n: number): string {
  if (n >= 1_000_000_000) return `${trimmed(n / 1_000_000_000)}B`;
  if (n >= 1_000_000) return `${trimmed(n / 1_000_000)}M`;
  if (n >= 1_000) return `${trimmed(n / 1_000)}K`;
  return String(Math.round(n));
}

export function fmtMs(n: number): string {
  return `${Math.round(n)}ms`;
}

/** A tick of a latency axis, where "1s" and "1.03s" must stay apart. */
export function fmtDurationAxis(ms: number): string {
  return ms >= 1000 ? `${trimmed(ms / 1000)}s` : fmtMs(ms);
}

/** A latency to read at a glance: "1.1s" from a second up, else milliseconds. */
export function fmtDuration(ms: number): string {
  return ms >= 1000 ? `${(ms / 1000).toFixed(1)}s` : fmtMs(ms);
}
