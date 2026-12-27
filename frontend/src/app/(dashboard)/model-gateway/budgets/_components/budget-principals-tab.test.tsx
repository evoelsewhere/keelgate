import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { recordCard } from '@keelgate/test-utils/record-card';
import { renderWithProviders } from '@keelgate/test-utils';
import { PreferencesProvider } from '../../../_preferences/preferences-context';
import { PREFERENCE_DEFAULTS } from '../../../_preferences/preferences.schema';

const refresh = vi.fn();
vi.mock('next/navigation', () => ({ useRouter: () => ({ refresh }) }));
vi.mock('../../../policy/_actions/tenant-budget', () => ({
  upsertTenantBudgetAction: vi.fn(),
  deleteTenantBudgetAction: vi.fn(),
}));
vi.mock('../../../policy/_actions/ticket-limit', () => ({
  putTicketLimitAction: vi.fn(),
  deleteTicketLimitAction: vi.fn(),
}));
vi.mock('../../../policy/_actions/grants', () => ({ updateGrantBudgetAction: vi.fn() }));
vi.mock('../../../policy/_actions/roles', () => ({ updateRoleBudgetAction: vi.fn() }));

import { BudgetsShell } from './budgets-shell';
import { stubViewport } from '../../_components/analytics/viewport-stub';
import {
  BUDGET_GRANTS,
  BUDGET_IDENTITIES,
  BUDGET_PRINCIPALS,
  BUDGET_ROLES,
} from '../../_components/gateway-mock-data';
import type { BudgetPrincipalsView } from '../../_types';
import { budgetState } from './budget-principal-format';

const WRITER = ['platform:budgets:read', 'platform:budgets:write'];

const inState = (state: string) =>
  BUDGET_PRINCIPALS.data.filter((p) => budgetState(p) === state).length;

function page(over: Partial<Parameters<typeof BudgetsShell>[0]> = {}, scopes = WRITER) {
  renderWithProviders(
    <PreferencesProvider initialPreferences={PREFERENCE_DEFAULTS}>
      <BudgetsShell
        principals={BUDGET_PRINCIPALS}
        roles={BUDGET_ROLES}
        grants={BUDGET_GRANTS}
        identities={BUDGET_IDENTITIES}
        initialError={null}
        {...over}
      />
    </PreferencesProvider>,
    { scopes },
  );
}

const rows = () => screen.getAllByRole('row').slice(1);
const cap = (over: object): BudgetPrincipalsView => ({
  ...BUDGET_PRINCIPALS,
  tenant_cap: {
    limit_usd: 5000,
    reset_cadence: 'monthly',
    spend_usd: 100,
    reached: false,
    ...over,
  },
});

afterEach(() => vi.clearAllMocks());

describe('Budgets on a wide screen', () => {
  beforeEach(() => stubViewport(true));

  it('narrows the list to the blocked or the near callers from their figure, and lets go', async () => {
    const user = userEvent.setup();
    page();
    expect(rows()).toHaveLength(BUDGET_PRINCIPALS.data.length);
    const blocked = screen.getByRole('button', { name: /^Blocked/ });
    await user.click(blocked);
    expect(rows()).toHaveLength(inState('blocked'));
    expect(within(rows()[0]!).getByText('Blocked')).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: /^Near limit/ }));
    expect(rows()).toHaveLength(inState('near'));
    await user.click(screen.getByRole('button', { name: /^Near limit/ }));
    expect(rows()).toHaveLength(BUDGET_PRINCIPALS.data.length);
  });

  it('comes back to the callers when a figure is pressed on another tab', async () => {
    const user = userEvent.setup();
    page();
    await user.click(screen.getByRole('tab', { name: 'Roles' }));
    await user.click(screen.getByRole('button', { name: /^Blocked/ }));
    expect(screen.getByRole('tab', { name: 'Callers' })).toHaveAttribute('aria-selected', 'true');
  });

  it('lists the blocked first', () => {
    page();
    expect(within(rows()[0]!).getByText('Blocked')).toBeInTheDocument();
  });

  it('shows the spend and "No limit" for a caller nothing limits', () => {
    const free = {
      ...BUDGET_PRINCIPALS.data[0]!,
      has_limit: false,
      spend_limit_reached: false,
      current_spend_usd: 12.4,
      categories: [],
    };
    page({ principals: { ...BUDGET_PRINCIPALS, data: [free] } });
    expect(within(rows()[0]!).getByText('$12.40 this month')).toBeInTheDocument();
    expect(within(rows()[0]!).getByText('No limit')).toBeInTheDocument();
  });

  it('shows what the tenant spent, not the sum of rows that share a delegated request', () => {
    page({ principals: { ...BUDGET_PRINCIPALS, tenant_spend_usd: 42.5 } });
    const figures = screen.getByRole('group', { name: 'Budget figures' });
    expect(within(figures).getByText('$42.50')).toBeInTheDocument();
  });

  it('says where a limit comes from by name, not by id', () => {
    page();
    expect(screen.getAllByText(/^(Grant to|Role: )/).length).toBeGreaterThan(0);
    for (const row of rows()) {
      expect(row).not.toHaveTextContent(/grant:[0-9a-f]{8}/);
    }
  });

  it('says first that the whole tenant is blocked at the cap', () => {
    page({ principals: cap({ spend_usd: 5000, reached: true }) });
    expect(screen.getByRole('alert')).toHaveTextContent('Every request of the tenant is blocked');
  });

  it('offers to set a cap where there is none', async () => {
    const user = userEvent.setup();
    page({ principals: { ...BUDGET_PRINCIPALS, tenant_cap: undefined } });
    expect(screen.queryByRole('button', { name: 'Edit tenant cap' })).not.toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Set a tenant cap' }));
    expect(screen.getByRole('dialog')).toHaveTextContent('Set a tenant cap');
  });

  it('turns the cap edit off for a cap managed in git', () => {
    page({ capDeclared: true });
    expect(screen.getByText('Managed in git')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Edit tenant cap' })).toBeDisabled();
  });

  it('opens one caller with what limits them', async () => {
    const user = userEvent.setup();
    page();
    await user.click(rows()[0]!);
    const dialog = screen.getByRole('dialog');
    expect(within(dialog).getByText('Comes from')).toBeInTheDocument();
    expect(within(dialog).getByText('Caller id')).toBeInTheDocument();
  });

  it('keeps the tabs when the list did not load, and offers to try again', async () => {
    const user = userEvent.setup();
    page({ principals: null, initialError: 'Failed to reach inference gateway' });
    expect(screen.queryByText('No tenant cap')).not.toBeInTheDocument();
    expect(screen.getByRole('alert')).toHaveTextContent('Budgets did not load');
    await user.click(screen.getByRole('button', { name: 'Try again' }));
    expect(refresh).toHaveBeenCalled();
    expect(screen.getByRole('tab', { name: 'Roles' })).toBeInTheDocument();
  });

  it('says when roles did not load while the callers still list', async () => {
    const user = userEvent.setup();
    page({ rolesError: 'You do not have access to roles.' });
    expect(rows().length).toBeGreaterThan(0);
    await user.click(screen.getByRole('tab', { name: 'Roles' }));
    expect(screen.getByText('Budgets of roles and grants did not load')).toBeInTheDocument();
  });

  it('says so when no one has spent anything', () => {
    page({ principals: { ...BUDGET_PRINCIPALS, data: [] } });
    expect(screen.getByText('No spend this month')).toBeInTheDocument();
  });
});

describe('Budgets on a phone', () => {
  beforeEach(() => stubViewport(false));

  it('keeps three figures and lists each caller with status, spend and bar', async () => {
    const user = userEvent.setup();
    page();
    expect(screen.queryByText('With a budget')).not.toBeInTheDocument();
    expect(screen.queryByRole('table')).not.toBeInTheDocument();
    const cards = screen.getAllByRole('button', { name: /^View / });
    expect(cards).toHaveLength(BUDGET_PRINCIPALS.data.length);
    const first = recordCard(/^View /);
    expect(first).toHaveTextContent('Blocked');
    expect(within(first).getByRole('progressbar')).toBeInTheDocument();
    await user.click(cards[0]!);
    expect(screen.getByRole('dialog')).toBeInTheDocument();
  });
});
