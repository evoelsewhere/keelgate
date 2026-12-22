import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, screen, within } from '@testing-library/react';
import { renderWithProviders } from '@keelgate/test-utils';

vi.mock('next/navigation', () => ({ useRouter: () => ({ refresh: vi.fn() }) }));
vi.mock('../../../policy/_actions/tenant-budget', () => ({
  upsertTenantBudgetAction: vi.fn(),
  deleteTenantBudgetAction: vi.fn(),
}));

import { BudgetPrincipalsTab } from './budget-principals-tab';
import { stubViewport } from '../../_components/analytics/viewport-stub';
import { BUDGET_PRINCIPALS } from '../../_components/gateway-mock-data';

const READER = ['platform:budgets:read'];

afterEach(() => vi.restoreAllMocks());

describe('BudgetPrincipalsTab on a wide screen', () => {
  beforeEach(() => stubViewport(true));

  it('lists the principals in a table with their status as a dot and a word', () => {
    renderWithProviders(<BudgetPrincipalsTab principals={BUDGET_PRINCIPALS} />, { scopes: READER });
    expect(screen.getByRole('table')).toBeInTheDocument();
    expect(screen.getAllByText(/^(OK|Near limit|Blocked|No budget)$/).length).toBeGreaterThan(0);
  });

  it('opens the detail of a row', () => {
    renderWithProviders(<BudgetPrincipalsTab principals={BUDGET_PRINCIPALS} />, { scopes: READER });
    const row = screen.getAllByRole('row', { name: /^View details for / })[0]!;
    fireEvent.click(row);
    expect(screen.getByRole('dialog')).toBeInTheDocument();
  });
});

describe('BudgetPrincipalsTab on a phone', () => {
  beforeEach(() => stubViewport(false));

  it('shows the tenant cap first, then one card per principal instead of a table', () => {
    renderWithProviders(<BudgetPrincipalsTab principals={BUDGET_PRINCIPALS} />, { scopes: READER });
    expect(screen.getByText('Tenant Cap')).toBeInTheDocument();
    expect(screen.queryByRole('table')).not.toBeInTheDocument();
    const cards = screen.getAllByRole('button', { name: /^View details for / });
    expect(cards).toHaveLength(BUDGET_PRINCIPALS.data.length);
  });

  it('opens the principal detail from a card', () => {
    renderWithProviders(<BudgetPrincipalsTab principals={BUDGET_PRINCIPALS} />, { scopes: READER });
    fireEvent.click(screen.getAllByRole('button', { name: /^View details for / })[0]!);
    const dialog = screen.getByRole('dialog');
    expect(within(dialog).getByText('Budget Sources')).toBeInTheDocument();
  });

  it('sorts the cards by the chosen order', () => {
    renderWithProviders(<BudgetPrincipalsTab principals={BUDGET_PRINCIPALS} />, { scopes: READER });
    fireEvent.change(screen.getByRole('combobox', { name: 'Sort by' }), {
      target: { value: 'spend' },
    });
    const top = [...BUDGET_PRINCIPALS.data].sort(
      (a, b) => b.current_spend_usd - a.current_spend_usd,
    )[0]!;
    const first = screen.getAllByRole('button', { name: /^View details for / })[0]!;
    expect(first).toHaveTextContent(top.display_name ?? top.principal_id.split('/').pop()!);
  });

  it('says so when no principal has budget activity', () => {
    renderWithProviders(<BudgetPrincipalsTab principals={{ ...BUDGET_PRINCIPALS, data: [] }} />, {
      scopes: READER,
    });
    expect(screen.getByText('No budget activity')).toBeInTheDocument();
  });
});
