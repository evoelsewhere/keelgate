import { dayIn } from '@keelgate/lib/time-zone';
import { fmtDateAxis } from '@keelgate/utils';
import type { AgentBudgetStatus, AgentInsightsResponse } from '@keelgate/shared/api';
import { closestToLimit } from './spend';
import type { BudgetRow, Period, PeriodData } from './spend';

/**
 * The axis label of a bucket, in the time zone its days are of: the clock time for 24h, the weekday
 * for 7d, and the first and last day beyond.
 */
export function trendLabel(
  period: Period,
  { start, end }: { start: string; end: string },
  timeZone: string,
): string {
  if (period === '24h') {
    return new Date(start).toLocaleTimeString('en-GB', {
      hour: '2-digit',
      minute: '2-digit',
      hour12: false,
      timeZone,
    });
  }
  if (period === '7d') {
    return new Date(start).toLocaleDateString('en-US', { weekday: 'short', timeZone });
  }
  const [first, last] = [Date.parse(start), Date.parse(end) - 1].map((at) =>
    fmtDateAxis(dayIn(at, timeZone)),
  ) as [string, string];
  if (first === last) return first;
  const [month, day] = last.split(' ') as [string, string];
  return `${first}–${first.startsWith(month) ? day : last}`;
}

export function toPeriodData(period: Period, resp: AgentInsightsResponse): PeriodData {
  return {
    usage: Object.fromEntries(resp.usage.map((u) => [u.agent_slug, u])),
    total: resp.total_cost_usd,
    ...(resp.outcomes ? { outcomes: resp.outcomes } : {}),
    models: resp.models.map((m) => ({ name: m.model_id, cost: m.estimated_cost_usd })),
    trend: {
      labels: resp.trend.map((p) => trendLabel(period, p, resp.time_zone)),
      values: resp.trend.map((p) => p.cost_usd),
    },
    previousTotal: resp.previous_total_usd,
  };
}

/** One row per agent that has a window limit, the closest to a limit first. */
export function toBudgetRows(
  budgets: AgentBudgetStatus[],
  agents: { slug: string; name: string }[],
): BudgetRow[] {
  const names = new Map(agents.map((a) => [a.slug, a.name]));
  return closestToLimit(
    budgets.map((b): BudgetRow => ({
      name: names.get(b.agent_slug) ?? b.agent_slug,
      windows: b.windows.map((w) => ({
        cadence: w.cadence,
        limit: w.limit_usd,
        spent: w.spend_usd,
        resetsAt: w.resets_at,
      })),
      ...(b.per_run_limit_usd ? { perRunLimit: b.per_run_limit_usd } : {}),
    })),
  );
}
