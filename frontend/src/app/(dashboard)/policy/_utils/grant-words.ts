/** @tier 3 — policy-scoped. A grant's type filters, budget and owner in words. */

import { fmtUsd } from '@keelgate/utils';
import type { BudgetAssignment, PrincipalType } from '../_types';

/** What the list offers to narrow to, one type at a time, and how a sentence names each. */
export const TYPE_FILTERS: { value: PrincipalType; label: string; noun: string }[] = [
  { value: 'HUMAN', label: 'People', noun: 'people' },
  { value: 'AGENT', label: 'Agents', noun: 'agents' },
  { value: 'PAT', label: 'API keys', noun: 'API keys' },
  { value: 'SERVICE', label: 'Triggers', noun: 'triggers' },
];

/** A grant's limits, one a line: per period, then per run. */
export function grantBudgetLines(budget: BudgetAssignment | null | undefined): string[] {
  if (!budget) return [];
  const period = budget.reset_cadence === 'weekly' ? 'week' : 'month';
  return [
    ...(budget.limit_usd ? [`${fmtUsd(budget.limit_usd)} a ${period}`] : []),
    ...(budget.per_run_limit_usd ? [`${fmtUsd(budget.per_run_limit_usd)} a run`] : []),
  ];
}

/** Why a budget is read-only, on a role as on a grant. */
export const BUDGET_NEEDS = 'Changing a budget needs platform:budgets:write.';

/** Where a grant that is not changed here is changed. */
export const CHANGED_AT: Record<Exclude<PrincipalType, 'HUMAN'>, string> = {
  AGENT: 'This grant belongs to an agent. Change it on the agent.',
  PAT: 'This grant belongs to an API key. Change it under API keys.',
  SERVICE: 'This grant belongs to a trigger. Change it under Triggers.',
};
