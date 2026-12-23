import { describe, expect, it } from 'vitest';
import { groupScopes, roleBudgetWords } from './scope-groups';

describe('groupScopes', () => {
  it('groups each scope once under everything before its action', () => {
    expect(
      groupScopes(['mcp:github:write', 'agents:read', 'mcp:github:read', 'agents:read', 'admin']),
    ).toEqual([
      { resource: 'admin', actions: [{ action: 'admin', scope: 'admin' }] },
      { resource: 'agents', actions: [{ action: 'read', scope: 'agents:read' }] },
      {
        resource: 'mcp:github',
        actions: [
          { action: 'read', scope: 'mcp:github:read' },
          { action: 'write', scope: 'mcp:github:write' },
        ],
      },
    ]);
  });
});

describe('roleBudgetWords', () => {
  it('says the amount, the period and whom it applies to', () => {
    expect(roleBudgetWords({ limit_usd: 50, reset_cadence: 'monthly' })).toEqual({
      amount: '$50.00 a month',
      applies: 'Each member',
    });
    expect(roleBudgetWords({ limit_usd: 20, reset_cadence: 'weekly', pooled: true })).toEqual({
      amount: '$20.00 a week',
      applies: 'Shared by all members',
    });
    expect(roleBudgetWords(null)).toBeNull();
  });
});
