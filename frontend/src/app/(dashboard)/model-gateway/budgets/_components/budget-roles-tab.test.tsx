import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, screen } from '@testing-library/react';
import { renderWithProviders } from '@keelgate/test-utils';

vi.mock('next/navigation', () => ({ useRouter: () => ({ refresh: vi.fn() }) }));
vi.mock('../../../policy/_actions/roles', () => ({
  upsertRoleAction: vi.fn(),
  updateRoleBudgetAction: vi.fn(),
}));

import { BudgetRolesTab } from './budget-roles-tab';
import { stubViewport } from '../../_components/analytics/viewport-stub';
import { PreferencesProvider } from '../../../_preferences/preferences-context';
import { PREFERENCE_DEFAULTS } from '../../../_preferences/preferences.schema';

afterEach(() => vi.restoreAllMocks());

const render = (ui: React.ReactElement, options: Parameters<typeof renderWithProviders>[1]) =>
  renderWithProviders(
    <PreferencesProvider initialPreferences={PREFERENCE_DEFAULTS}>{ui}</PreferencesProvider>,
    options,
  );

const ROLES = [{ id: 'r1', tenant_id: 't', role: 'engineer', scopes: [], created_at: '' }];

describe('BudgetRolesTab', () => {
  beforeEach(() => stubViewport(true));

  it.each([
    [['platform:budgets:read', 'platform:budgets:write'], true],
    [['platform:budgets:read', 'platform:roles:write'], false],
  ])('with %j enables the role budget edit: %s', (scopes, enabled) => {
    render(<BudgetRolesTab roles={ROLES} />, { scopes });
    const edit = screen.getByRole('button', { name: 'Edit budget for engineer' });
    expect(!(edit as HTMLButtonElement).disabled).toBe(enabled);
  });
});

describe('BudgetRolesTab managed in git', () => {
  beforeEach(() => stubViewport(true));

  const WRITER = ['platform:budgets:read', 'platform:budgets:write'];

  it('does not say that nobody was seen when the callers did not load', () => {
    const { rerender } = render(<BudgetRolesTab roles={[ROLES[0]!]} callers={[]} />, {
      scopes: [],
    });
    expect(screen.getByText('None seen')).toBeTruthy();
    rerender(<BudgetRolesTab roles={[ROLES[0]!]} callers={null} />);
    expect(screen.queryByText('None seen')).toBeNull();
    expect(screen.getByText('Did not load')).toBeTruthy();
  });

  it('turns the budget edit off on a declared role', () => {
    render(<BudgetRolesTab roles={[{ ...ROLES[0]!, source: 'declared' as const }]} />, {
      scopes: WRITER,
    });
    expect(screen.getByText('Managed in git')).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Edit budget for engineer' })).toBeDisabled();
  });

  it('turns the budget edit off in a locked tenant', () => {
    render(<BudgetRolesTab roles={ROLES} />, { scopes: WRITER, apiAuthoring: false });
    expect(screen.getByRole('button', { name: 'Edit budget for engineer' })).toBeDisabled();
  });
});

describe('BudgetRolesTab narrow screen', () => {
  beforeEach(() => stubViewport(false));

  const WRITER = ['platform:budgets:read', 'platform:budgets:write'];
  const budgeted = {
    ...ROLES[0]!,
    budget: { limit_usd: 250, reset_cadence: 'monthly' as const, pooled: true },
  };

  it('shows a card per role with its budget instead of a table', () => {
    render(<BudgetRolesTab roles={[budgeted]} />, { scopes: WRITER });
    expect(screen.queryByRole('table')).not.toBeInTheDocument();
    expect(screen.getByText('engineer')).toBeInTheDocument();
    expect(screen.getByText('$250 a month, shared by the team')).toBeInTheDocument();
  });

  it('keeps the budget edit on the card, enabled only with the write scope', () => {
    render(<BudgetRolesTab roles={ROLES} />, { scopes: WRITER });
    const edit = screen.getByRole('button', { name: 'Edit budget for engineer' });
    expect(edit).toBeEnabled();
    fireEvent.click(edit);
    expect(screen.getByRole('dialog')).toBeInTheDocument();
  });

  it('turns the edit off on a role managed in git', () => {
    render(<BudgetRolesTab roles={[{ ...ROLES[0]!, source: 'declared' as const }]} />, {
      scopes: WRITER,
    });
    expect(screen.getByText('Managed in git')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Edit budget for engineer' })).toBeDisabled();
  });

  it('says so when no roles are configured', () => {
    render(<BudgetRolesTab roles={[]} />, { scopes: WRITER });
    expect(screen.getByText(/No roles yet/)).toBeInTheDocument();
  });
});
