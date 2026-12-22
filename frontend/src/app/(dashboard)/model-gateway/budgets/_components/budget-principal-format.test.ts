import { describe, expect, it } from 'vitest';
import type { BudgetCategoryStatus, BudgetPrincipalRow } from '../../_types';
import {
  budgetState,
  decidingSource,
  limitWords,
  money,
  sourceDetail,
  sourceState,
  usedRank,
} from './budget-principal-format';

const category = (limit: number, spend: number): BudgetCategoryStatus => ({
  source: 'role',
  id: 'engineer',
  limit_usd: limit,
  reset_cadence: 'monthly',
  spend_usd: spend,
});

const row = (over: Partial<BudgetPrincipalRow>): BudgetPrincipalRow =>
  ({
    principal_id: 'p',
    has_limit: true,
    effective_limit_usd: 100,
    effective_spend_usd: 10,
    effective_reset_cadence: 'monthly',
    current_spend_usd: 10,
    spend_limit_reached: false,
    categories: [],
    ...over,
  }) as BudgetPrincipalRow;

describe('budget words', () => {
  it('writes money and limits plainly', () => {
    expect(money(1500)).toBe('$1,500');
    expect(money(802.5)).toBe('$802.50');
    expect(limitWords(800, 'monthly')).toBe('$800 a month');
    expect(limitWords(2500, 'weekly')).toBe('$2,500 a week');
  });

  it('writes what one source holds', () => {
    expect(sourceDetail({ ...category(1500, 812), per_run_limit_usd: 12, pooled: true })).toBe(
      '$812.00 of $1,500 a month, $12 a run, shared by the team',
    );
  });
});

describe('budget state', () => {
  it('is blocked, near, within or without a limit', () => {
    expect(budgetState(row({ spend_limit_reached: true }))).toBe('blocked');
    expect(budgetState(row({ effective_spend_usd: 80 }))).toBe('near');
    expect(budgetState(row({}))).toBe('within');
    expect(budgetState(row({ has_limit: false }))).toBe('none');
  });

  it('orders blocked first and no limit last', () => {
    const rows = [
      row({ principal_id: 'none', has_limit: false }),
      row({ principal_id: 'near', effective_spend_usd: 99 }),
      row({ principal_id: 'blocked', spend_limit_reached: true }),
    ];
    expect(rows.sort((a, b) => usedRank(b) - usedRank(a)).map((r) => r.principal_id)).toEqual([
      'blocked',
      'near',
      'none',
    ]);
  });

  it('names the source whose limit the row shows', () => {
    const categories = [category(50, 1), { ...category(100, 1), id: 'lead' }];
    expect(decidingSource(row({ categories }))?.id).toBe('lead');
  });

  it('marks one source that is near or over', () => {
    expect(sourceState(category(0, 50))).toBeNull();
    expect(sourceState(category(100, 40))).toBeNull();
    expect(sourceState(category(100, 80))).toBe('near');
    expect(sourceState(category(100, 100))).toBe('blocked');
  });
});
