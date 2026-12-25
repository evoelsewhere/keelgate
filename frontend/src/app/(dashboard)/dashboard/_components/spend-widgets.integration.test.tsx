/** Integration tests for My usage on the dashboard: which limit it shows. */
import { describe, expect, it } from 'vitest';
import { screen } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { renderWithProviders, server } from '@keelgate/test-utils';
import type { BudgetCeilingStatus, BudgetStatus } from '../../model-gateway/_types';
import { ResourceProvider } from '../_hooks/use-resource';
import { MyUsageWidget } from './spend-widgets';

const ceiling = (over: Partial<BudgetCeilingStatus>): BudgetCeilingStatus => ({
  scope: 'principal',
  id: 'u1',
  window: 'weekly',
  limit_usd: 100,
  spend_usd: 10,
  reached: false,
  ...over,
});

function show(budget: Partial<BudgetStatus>, status = 200) {
  server.use(
    http.get('/api/analytics/me', () =>
      HttpResponse.json({ kpis: { estimated_cost_usd: 6, total_requests: 4, total_tokens: 90 } }),
    ),
    http.get('/api/usage/budget', () =>
      HttpResponse.json(
        {
          monthly_budget_usd: 0,
          current_spend_usd: 0,
          spend_limit_reached: false,
          has_limit: true,
          ...budget,
        },
        { status },
      ),
    ),
  );
  renderWithProviders(
    <ResourceProvider>
      <MyUsageWidget period="30d" />
    </ResourceProvider>,
  );
}

describe('MyUsageWidget', () => {
  it('shows a weekly limit of a person without a monthly one', async () => {
    show({ ceilings: [ceiling({ spend_usd: 42 })] });
    expect(await screen.findByText('Weekly budget')).toBeInTheDocument();
    expect(screen.getByText('$42.00 of $100.00')).toBeInTheDocument();
    expect(screen.queryByText(/no (monthly|spending) limit/i)).not.toBeInTheDocument();
  });

  it('shows the limit that is nearest to being reached, and how many there are', async () => {
    show({
      monthly_budget_usd: 400,
      current_spend_usd: 40,
      ceilings: [
        ceiling({ window: 'monthly', limit_usd: 400, spend_usd: 40 }),
        ceiling({ scope: 'role_pool', id: 'engineering', limit_usd: 2_000, spend_usd: 1_800 }),
        ceiling({
          scope: 'tenant',
          id: 't1',
          window: 'monthly',
          limit_usd: 9_000,
          spend_usd: 5_000,
        }),
      ],
    });
    expect(await screen.findByText('Team pool (engineering), weekly')).toBeInTheDocument();
    expect(screen.getByText('Near the limit')).toBeInTheDocument();
    expect(screen.getByText('The nearest of 3 limits')).toBeInTheDocument();
    expect(screen.queryByText('Monthly budget')).not.toBeInTheDocument();
  });

  it('says that requests are blocked when the limit of the tenant is reached', async () => {
    show({
      spend_limit_reached: true,
      ceilings: [
        ceiling({ spend_usd: 99 }),
        ceiling({ scope: 'tenant', id: 't1', window: 'monthly', spend_usd: 100, reached: true }),
      ],
    });
    expect(
      await screen.findByText(
        'Requests are blocked until the month resets. The tenant cap is used up.',
      ),
    ).toBeInTheDocument();
    expect(screen.getByText('Tenant cap, monthly')).toBeInTheDocument();
  });

  it('does not deny a limit that the gateway does not describe', async () => {
    show({});
    expect(await screen.findByText('A spending limit applies to you.')).toBeInTheDocument();
  });

  it('says that no limit applies only when none does', async () => {
    show({ has_limit: false });
    expect(await screen.findByText('No spending limit applies to you.')).toBeInTheDocument();
  });

  it('says that the limits did not load', async () => {
    show({}, 502);
    expect(await screen.findByText('Your spending limits did not load.')).toBeInTheDocument();
  });
});
