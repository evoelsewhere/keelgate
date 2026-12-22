/** @tier 3 — model-gateway-scoped. Number and label formats shared by the usage charts and cards. */
import { fmtCost, fmtUsd } from '@keelgate/utils';

const ISO_DAY = /^\d{4}-\d{2}-\d{2}$/;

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
  return `$${n.toFixed(2)}`;
}

/** 1.2M, 340K, 12: the compact form of a count of tokens or requests. */
export function fmtCompact(n: number): string {
  if (n >= 1_000_000_000) return `${(n / 1_000_000_000).toFixed(1)}B`;
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(1)}M`;
  if (n >= 1_000) return `${(n / 1_000).toFixed(0)}K`;
  return String(Math.round(n));
}

export function fmtMs(n: number): string {
  return `${Math.round(n)}ms`;
}
