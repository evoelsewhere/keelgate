import { describe, expect, it } from 'vitest';
import { grantBudgetLines } from './grant-words';

describe('grantBudgetLines', () => {
  it('writes each limit on a line of its own', () => {
    expect(
      grantBudgetLines({ limit_usd: 50, reset_cadence: 'weekly', per_run_limit_usd: 5 }),
    ).toEqual(['$50.00 a week', '$5.00 a run']);
    expect(grantBudgetLines({ reset_cadence: 'monthly', per_run_limit_usd: 2 })).toEqual([
      '$2.00 a run',
    ]);
    expect(grantBudgetLines(null)).toEqual([]);
  });
});
