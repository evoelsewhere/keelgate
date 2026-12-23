/** @tier 3 — policy-scoped. Scopes by the resource they act on, and a role's budget in words. */

import { fmtUsd } from '@keelgate/utils';
import type { BudgetAssignment } from '../_types';

export interface ScopeGroup {
  /** Every segment of the scope but the last: `mcp:github`. */
  resource: string;
  actions: { action: string; scope: string }[];
}

/** Each scope once, grouped by resource, both in alphabetical order. */
export function groupScopes(scopes: readonly string[]): ScopeGroup[] {
  const groups = new Map<string, ScopeGroup>();
  for (const scope of [...new Set(scopes)].sort()) {
    const cut = scope.lastIndexOf(':');
    const resource = cut < 0 ? scope : scope.slice(0, cut);
    const group = groups.get(resource) ?? { resource, actions: [] };
    group.actions.push({ action: scope.slice(cut + 1), scope });
    groups.set(resource, group);
  }
  return [...groups.values()];
}

/** "$50.00 a month" and whom it applies to, or null when the role caps nothing. */
export function roleBudgetWords(
  budget: BudgetAssignment | null | undefined,
): { amount: string; applies: string } | null {
  if (!budget?.limit_usd) return null;
  const period = budget.reset_cadence === 'weekly' ? 'week' : 'month';
  return {
    amount: `${fmtUsd(budget.limit_usd)} a ${period}`,
    applies: budget.pooled ? 'Shared by all members' : 'Each member',
  };
}
