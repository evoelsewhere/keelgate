// The two budgets of an agent form: what was typed, why it cannot be saved, and what is sent.

import {
  budgetFromLimitValues,
  budgetLimitProblem,
  EMPTY_BUDGET_LIMIT_VALUES,
} from '@keelgate/components';
import type { AgentBudget } from '@keelgate/shared/api';

/** Each switch is apart from its text, so an emptied amount stays on and is refused. */
export interface AgentBudgetValues {
  agentBudgetOn: boolean;
  agentBudgetUsd: string;
  agentBudgetCadence: 'weekly' | 'monthly';
  runBudgetOn: boolean;
  runBudgetUsd: string;
}

/** The form's values for a stored budget. A budget that is off starts from a suggested amount. */
export function agentBudgetValues(budget: AgentBudget | null | undefined): AgentBudgetValues {
  return {
    agentBudgetOn: (budget?.limit_usd ?? 0) > 0,
    agentBudgetUsd: budget?.limit_usd ? String(budget.limit_usd) : '500.00',
    agentBudgetCadence: budget?.reset_cadence === 'weekly' ? 'weekly' : 'monthly',
    runBudgetOn: (budget?.per_run_limit_usd ?? 0) > 0,
    runBudgetUsd: budget?.per_run_limit_usd ? String(budget.per_run_limit_usd) : '5.00',
  };
}

export interface AgentBudgetErrors {
  agentBudget?: string;
  runBudget?: string;
}

const HOW = 'must be a number above 0, without commas or a currency sign.';

/** Why each switched-on budget cannot be saved; empty when both can. */
export function agentBudgetErrors(values: AgentBudgetValues): AgentBudgetErrors {
  const agent = { ...EMPTY_BUDGET_LIMIT_VALUES, spendOn: true, spendUsd: values.agentBudgetUsd };
  const run = { ...EMPTY_BUDGET_LIMIT_VALUES, perRunOn: true, perRunUsd: values.runBudgetUsd };
  return {
    ...(values.agentBudgetOn &&
      budgetLimitProblem(agent, 'grant') !== null && { agentBudget: `The agent budget ${HOW}` }),
    ...(values.runBudgetOn &&
      budgetLimitProblem(run, 'grant') !== null && { runBudget: `The run budget ${HOW}` }),
  };
}

/** The budget to send, or null when none is on. Call it only without `agentBudgetErrors`. */
export function agentBudgetPayload(values: AgentBudgetValues): AgentBudget | null {
  return budgetFromLimitValues(
    {
      spendOn: values.agentBudgetOn,
      spendUsd: values.agentBudgetUsd,
      cadence: values.agentBudgetCadence,
      perRunOn: values.runBudgetOn,
      perRunUsd: values.runBudgetUsd,
      pooled: false,
    },
    'grant',
  );
}

/** What a save would change: a budget that is off is the same whatever its field holds. */
export function sameAgentBudget(a: AgentBudgetValues, b: AgentBudgetValues): boolean {
  if (!a.agentBudgetOn || !b.agentBudgetOn) return a.agentBudgetOn === b.agentBudgetOn;
  return a.agentBudgetUsd === b.agentBudgetUsd && a.agentBudgetCadence === b.agentBudgetCadence;
}

export function sameRunBudget(a: AgentBudgetValues, b: AgentBudgetValues): boolean {
  if (!a.runBudgetOn || !b.runBudgetOn) return a.runBudgetOn === b.runBudgetOn;
  return a.runBudgetUsd === b.runBudgetUsd;
}
