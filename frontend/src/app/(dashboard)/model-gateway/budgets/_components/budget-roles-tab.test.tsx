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

afterEach(() => vi.restoreAllMocks());

const ROLES = [{ id: 'r1', tenant_id: 't', role: 'engineer', scopes: [], created_at: '' }];

describe('BudgetRolesTab', () => {
  beforeEach(() => stubViewport(true));

  it.each([
    [['platform:budgets:read', 'platform:budgets:write'], true],
    [['platform:budgets:read', 'platform:roles:write'], false],
  ])('with %j enables the role budget edit: %s', (scopes, enabled) => {
    renderWithProviders(<BudgetRolesTab roles={ROLES} />, { scopes });
    const edit = screen.getByRole('button', { name: 'Edit budget for engineer' });
    expect(!(edit as HTMLButtonElement).disabled).toBe(enabled);
  });
});

describe('BudgetRolesTab managed in git', () => {
  beforeEach(() => stubViewport(true));

  const WRITER = ['platform:budgets:read', 'platform:budgets:write'];

  it('offers no budget edit on a declared role', () => {
    renderWithProviders(
      <BudgetRolesTab roles={[{ ...ROLES[0]!, source: 'declared' as const }]} />,
      {
        scopes: WRITER,
      },
    );
    expect(screen.getByText('Managed in git')).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Edit budget for engineer' })).toBeNull();
  });

  it('offers no budget edit in a locked tenant', () => {
    renderWithProviders(<BudgetRolesTab roles={ROLES} />, { scopes: WRITER, apiAuthoring: false });
    expect(screen.queryByRole('button', { name: 'Edit budget for engineer' })).toBeNull();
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
    renderWithProviders(<BudgetRolesTab roles={[budgeted]} />, { scopes: WRITER });
    expect(screen.queryByRole('table')).not.toBeInTheDocument();
    expect(screen.getByText('engineer')).toBeInTheDocument();
    expect(screen.getByText('$250.00/mo')).toBeInTheDocument();
    expect(screen.getByText('pool')).toBeInTheDocument();
  });

  it('keeps the budget edit on the card, enabled only with the write scope', () => {
    renderWithProviders(<BudgetRolesTab roles={ROLES} />, { scopes: WRITER });
    const edit = screen.getByRole('button', { name: 'Edit budget for engineer' });
    expect(edit).toBeEnabled();
    fireEvent.click(edit);
    expect(screen.getByRole('dialog')).toBeInTheDocument();
  });

  it('offers no edit on a role managed in git', () => {
    renderWithProviders(
      <BudgetRolesTab roles={[{ ...ROLES[0]!, source: 'declared' as const }]} />,
      {
        scopes: WRITER,
      },
    );
    expect(screen.getByText('Managed in git')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Edit budget for engineer' })).toBeNull();
  });

  it('says so when no roles are configured', () => {
    renderWithProviders(<BudgetRolesTab roles={[]} />, { scopes: WRITER });
    expect(screen.getByText('No roles configured')).toBeInTheDocument();
  });
});
