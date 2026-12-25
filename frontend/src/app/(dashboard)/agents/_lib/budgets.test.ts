import { describe, expect, it } from 'vitest';
import {
  agentBudgetErrors,
  agentBudgetPayload,
  agentBudgetValues,
  sameAgentBudget,
  sameRunBudget,
} from './budgets';

const OFF = agentBudgetValues(null);

describe('agent budgets', () => {
  it.each(['1,000', '5,00', '$50', 'abc', '', ' ', '0', '-1', '1e999'])(
    'refuses "%s" while its switch is on, and not while it is off',
    (typed) => {
      const values = { ...OFF, agentBudgetUsd: typed, runBudgetUsd: typed };
      expect(agentBudgetErrors(values)).toEqual({});
      expect(agentBudgetErrors({ ...values, agentBudgetOn: true })).toEqual({
        agentBudget:
          'The agent budget must be a number above 0, without commas or a currency sign.',
      });
      expect(agentBudgetErrors({ ...values, runBudgetOn: true })).toEqual({
        runBudget: 'The run budget must be a number above 0, without commas or a currency sign.',
      });
    },
  );

  it('sends the amounts that are on, and nothing when none is', () => {
    expect(agentBudgetPayload(OFF)).toBeNull();
    expect(agentBudgetPayload({ ...OFF, agentBudgetOn: true, agentBudgetUsd: '1000.50' })).toEqual({
      limit_usd: 1000.5,
      reset_cadence: 'monthly',
    });
    expect(agentBudgetPayload({ ...OFF, runBudgetOn: true, runBudgetUsd: '4' })).toEqual({
      per_run_limit_usd: 4,
      reset_cadence: 'monthly',
    });
  });

  it('reads a stored budget back', () => {
    const stored = { limit_usd: 150, reset_cadence: 'weekly', per_run_limit_usd: 4 };
    expect(agentBudgetPayload(agentBudgetValues(stored))).toEqual(stored);
  });

  it('calls a budget that stays off unchanged, whatever its field holds', () => {
    expect(sameAgentBudget(OFF, { ...OFF, agentBudgetUsd: '9' })).toBe(true);
    expect(sameAgentBudget(OFF, { ...OFF, agentBudgetOn: true })).toBe(false);
    expect(sameRunBudget(OFF, { ...OFF, runBudgetUsd: '9' })).toBe(true);
    const on = { ...OFF, agentBudgetOn: true };
    expect(sameAgentBudget(on, { ...on, agentBudgetCadence: 'weekly' })).toBe(false);
  });
});
