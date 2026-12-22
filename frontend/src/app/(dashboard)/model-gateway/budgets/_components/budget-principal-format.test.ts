import { describe, expect, it } from 'vitest';
import type { BudgetCategoryStatus } from '../../_types';
import { chipStatus } from './budget-principal-format';

const category = (limit: number, spend: number): BudgetCategoryStatus => ({
  source: 'role',
  id: 'engineer',
  limit_usd: limit,
  reset_cadence: 'monthly',
  spend_usd: spend,
});

describe('chipStatus', () => {
  it('draws no dot for a source with no limit', () => {
    expect(chipStatus(category(0, 50))).toBeNull();
  });

  it('draws no dot while a source is well within its limit', () => {
    expect(chipStatus(category(100, 40))).toBeNull();
  });

  it('marks a source at 80% of its limit as near', () => {
    expect(chipStatus(category(100, 80))).toBe('degraded');
  });

  it('marks a source at its limit as over', () => {
    expect(chipStatus(category(100, 100))).toBe('error');
  });
});
