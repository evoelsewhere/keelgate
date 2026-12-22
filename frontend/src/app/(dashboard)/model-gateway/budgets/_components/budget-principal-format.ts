/** @tier 3 — budgets-page-scoped. What the page says about a budget and who it limits. */
import { fmtUsd } from '@keelgate/utils';
import type { BudgetCategoryStatus, BudgetPrincipalRow } from '../../_types';

export const NEAR_LIMIT_THRESHOLD = 0.8;

// utilisation compares effective_spend_usd (window-matched to the effective
// limit) against the limit. Using current_spend_usd (always monthly) against a
// weekly effective limit would inflate the ratio by 4-5x for weekly principals.
export function utilisation(p: BudgetPrincipalRow): number {
  if (!p.has_limit || p.effective_limit_usd <= 0) return 0;
  return p.effective_spend_usd / p.effective_limit_usd;
}

export type BudgetState = 'blocked' | 'near' | 'within' | 'none';

export function budgetState(p: BudgetPrincipalRow): BudgetState {
  if (!p.has_limit) return 'none';
  if (p.spend_limit_reached) return 'blocked';
  return utilisation(p) >= NEAR_LIMIT_THRESHOLD ? 'near' : 'within';
}

export const STATE_WORDS = {
  blocked: { label: 'Blocked', dot: 'error' },
  near: { label: 'Near limit', dot: 'degraded' },
  within: { label: 'Within limit', dot: 'healthy' },
  none: { label: 'No limit', dot: 'muted' },
} as const;

/** Orders the list: blocked first, then by the share used, with no limit last. */
export const usedRank = (p: BudgetPrincipalRow): number =>
  !p.has_limit ? -1 : (p.spend_limit_reached ? 1000 : 0) + utilisation(p);

/** Whole dollars stay whole: a limit is "$1,500", a spend "$802.50". */
export const money = (usd: number): string =>
  Number.isInteger(usd) ? `$${usd.toLocaleString('en-US')}` : fmtUsd(usd);

export const limitWords = (limit: number, cadence: string | undefined): string =>
  `${money(limit)} a ${cadence === 'weekly' ? 'week' : 'month'}`;

export const sourceName = (cat: BudgetCategoryStatus, holder: string): string =>
  cat.source === 'grant' ? `Grant to ${holder}` : `Role: ${cat.id}`;

/** The source the row's limit comes from. */
export function decidingSource(p: BudgetPrincipalRow): BudgetCategoryStatus | undefined {
  return (
    p.categories.find(
      (c) =>
        !c.pooled &&
        c.limit_usd === p.effective_limit_usd &&
        c.reset_cadence === p.effective_reset_cadence,
    ) ?? p.categories[0]
  );
}

/** One source's own figures: its spend, its limits, and whether a team shares it. */
export function sourceDetail(cat: BudgetCategoryStatus): string {
  return [
    cat.limit_usd > 0
      ? `${fmtUsd(cat.spend_usd)} of ${limitWords(cat.limit_usd, cat.reset_cadence)}`
      : null,
    cat.per_run_limit_usd ? `${money(cat.per_run_limit_usd)} a run` : null,
    cat.pooled ? 'shared by the team' : null,
  ]
    .filter(Boolean)
    .join(', ');
}

/** Whether one source on its own is near or over its limit; null when it is neither. */
export function sourceState(cat: BudgetCategoryStatus): 'near' | 'blocked' | null {
  if (cat.limit_usd <= 0) return null;
  if (cat.spend_usd >= cat.limit_usd) return 'blocked';
  return cat.spend_usd / cat.limit_usd >= NEAR_LIMIT_THRESHOLD ? 'near' : null;
}
