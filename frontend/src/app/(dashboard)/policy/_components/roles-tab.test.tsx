import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { renderWithProviders } from '@keelgate/test-utils';
import { VIEWPORT, setViewportWidth } from '@keelgate/test-utils/viewport';
import { deleteRoleAction, updateRoleBudgetAction, upsertRoleAction } from '../_actions/roles';
import { RolesTab } from './roles-tab';
import type { RoleEntry } from '../_types';

vi.mock('next/navigation', () => ({ useRouter: () => ({ refresh: vi.fn(), push: vi.fn() }) }));
vi.mock('../_actions/roles', () => ({
  upsertRoleAction: vi.fn(async () => ({ ok: true, data: {} })),
  updateRoleBudgetAction: vi.fn(async () => ({ ok: true, data: {} })),
  deleteRoleAction: vi.fn(async () => ({ ok: true, data: undefined })),
  createRoleAction: vi.fn(),
}));

const ROLES: RoleEntry[] = [
  {
    id: 'r1',
    tenant_id: 't',
    role: 'platform-admin',
    scopes: ['platform:grants:read'],
    created_at: '',
    reserved: true,
  },
  {
    id: 'r2',
    tenant_id: 't',
    role: 'engineer',
    scopes: ['agents:read', 'agents:write', 'mcp:github:read', 'inference:invoke'],
    budget: { limit_usd: 50, reset_cadence: 'monthly' },
    created_at: '2026-10-01T00:00:00Z',
  },
];

const WRITER = ['platform:roles:read', 'platform:roles:write'];
const BUDGETS = [...WRITER, 'platform:budgets:write'];

function render(
  scopes = WRITER,
  props: Partial<Parameters<typeof RolesTab>[0]> = {},
  options: { apiAuthoring?: boolean } = {},
) {
  return renderWithProviders(
    <RolesTab initialRoles={ROLES} availableScopes={[]} initialError={null} {...props} />,
    { scopes, ...options },
  );
}

const menu = async (role: string) => {
  screen.getByRole('button', { name: `Actions for ${role}` }).focus();
  await userEvent.keyboard('{Enter}');
};

afterEach(() => vi.clearAllMocks());

describe('the roles table', () => {
  beforeEach(() => setViewportWidth(VIEWPORT.desktop));

  it('lists a role on one row with its scopes by resource and its budget', () => {
    render();
    const row = screen.getByRole('row', { name: 'Open role engineer' });
    expect(row).toHaveTextContent('agents: read, write');
    expect(row).toHaveTextContent('inference: invoke');
    expect(row).toHaveTextContent('+1');
    expect(row).toHaveTextContent('$50.00 a month');
    expect(row).toHaveTextContent('Each member');
    expect(screen.getByRole('row', { name: 'Open role platform-admin' })).toHaveTextContent(
      'Reserved',
    );
  });

  it('opens a reserved role to read, saying why, with every scope', () => {
    render();
    fireEvent.click(screen.getByRole('row', { name: 'Open role platform-admin' }));
    const dialog = within(screen.getByRole('dialog'));
    expect(dialog.getByText(/The platform maintains this role/)).toBeInTheDocument();
    expect(dialog.getByRole('button', { name: 'Copy platform:grants:read' })).toBeInTheDocument();
    expect(dialog.queryByRole('button', { name: 'Edit' })).toBeNull();
    expect(dialog.queryByRole('button', { name: 'Delete' })).toBeNull();
  });

  it('offers a reserved role no edit or delete in its menu', async () => {
    render();
    await menu('platform-admin');
    expect(screen.getAllByRole('menuitem').map((item) => item.textContent)).toEqual(['View']);
    expect(screen.getByText(/The platform maintains this role/)).toBeInTheDocument();
  });

  it('keeps edit and delete in view, disabled and explained, without the permission', async () => {
    render(['platform:roles:read']);
    expect(screen.getByRole('button', { name: /create role/i })).toBeDisabled();
    await menu('engineer');
    expect(screen.getByRole('menuitem', { name: 'Edit' })).toHaveAttribute('aria-disabled', 'true');
    expect(screen.getByRole('menuitem', { name: 'Delete' })).toHaveAttribute(
      'aria-disabled',
      'true',
    );
    expect(screen.getByText('Changing roles needs platform:roles:write.')).toBeInTheDocument();
  });

  it('says where a role managed in git is changed', () => {
    render(WRITER, {
      initialRoles: [
        { ...ROLES[1]!, source: 'declared', repository: 'github.com/acme/platform-config' },
      ],
    });
    fireEvent.click(screen.getByRole('row', { name: 'Open role engineer' }));
    const dialog = screen.getByRole('dialog');
    expect(dialog).toHaveTextContent('Make changes in that repository.');
    expect(within(dialog).queryByRole('button', { name: 'Edit' })).toBeNull();
  });

  it('offers no create in a locked tenant and says why', () => {
    render(WRITER, {}, { apiAuthoring: false });
    expect(screen.queryByRole('button', { name: /create role/i })).toBeNull();
    expect(screen.getByText(/Roles in this tenant are managed in git/)).toBeInTheDocument();
  });

  it('asks before it deletes, and deletes by name', async () => {
    render();
    fireEvent.click(screen.getByRole('row', { name: 'Open role engineer' }));
    fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Delete' }));
    expect(screen.getByText(/People who sign in with "engineer" lose its scopes/)).toBeVisible();
    expect(deleteRoleAction).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: 'Delete' }));
    await waitFor(() => expect(deleteRoleAction).toHaveBeenCalledWith('engineer'));
  });
});

describe('editing a role', () => {
  beforeEach(() => setViewportWidth(VIEWPORT.desktop));

  const edit = () => {
    fireEvent.click(screen.getByRole('row', { name: 'Open role engineer' }));
    fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Edit' }));
    return within(screen.getByRole('dialog'));
  };
  const save = (dialog: ReturnType<typeof edit>) =>
    fireEvent.click(dialog.getByRole('button', { name: 'Save role' }));

  it('saves the scopes and leaves an unchanged budget out of the save', async () => {
    render(BUDGETS);
    save(edit());
    await waitFor(() => expect(upsertRoleAction).toHaveBeenCalled());
    expect(vi.mocked(upsertRoleAction).mock.calls[0]![0]).not.toHaveProperty('budget');
    expect(updateRoleBudgetAction).not.toHaveBeenCalled();
  });

  // A save without a budget keeps the stored one, so removing it is its own call.
  it('removes a budget that is switched off', async () => {
    render(BUDGETS);
    const dialog = edit();
    fireEvent.click(dialog.getByRole('switch', { name: 'Spend limit' }));
    save(dialog);
    await waitFor(() => expect(updateRoleBudgetAction).toHaveBeenCalledWith('engineer', null));
  });

  it('shows the budget read-only without the budget permission and still saves', async () => {
    render(WRITER);
    const dialog = edit();
    expect(dialog.getByRole('switch', { name: 'Spend limit' })).toBeDisabled();
    expect(dialog.getByText(/platform:budgets:write/)).toBeInTheDocument();
    save(dialog);
    await waitFor(() => expect(upsertRoleAction).toHaveBeenCalled());
    expect(vi.mocked(upsertRoleAction).mock.calls[0]![0]).not.toHaveProperty('budget');
    expect(updateRoleBudgetAction).not.toHaveBeenCalled();
  });

  it('lists only the scopes of the role when the vocabulary did not load', () => {
    const scopesError = 'You do not have access to the scope vocabulary.';
    render(WRITER, { scopesError });
    expect(
      edit().getByText(`${scopesError} Only the role's current scopes are listed.`),
    ).toBeInTheDocument();
  });
});

describe('the other layouts', () => {
  it('shows rows, with no view switch, below the width a table needs', () => {
    setViewportWidth(VIEWPORT.phone);
    render();
    expect(screen.queryByRole('table')).toBeNull();
    expect(screen.queryByRole('button', { name: 'Card view' })).toBeNull();
    expect(screen.getByRole('button', { name: 'Open role engineer' })).toBeInTheDocument();
  });

  it('offers cards as the second view', () => {
    setViewportWidth(VIEWPORT.desktop);
    render();
    fireEvent.click(screen.getByRole('button', { name: 'Card view' }));
    expect(screen.queryByRole('table')).toBeNull();
    expect(screen.getByRole('button', { name: 'Actions for engineer' })).toBeInTheDocument();
  });

  it('says that the roles did not load and offers to try again', () => {
    render(WRITER, { initialRoles: [], initialError: 'The policy service did not answer.' });
    expect(screen.getByRole('alert')).toHaveTextContent('Roles did not load');
    expect(screen.getByRole('button', { name: 'Try again' })).toBeInTheDocument();
  });

  it('says what a role is when there is none', () => {
    render(WRITER, { initialRoles: [] });
    expect(screen.getByRole('heading', { name: 'No roles yet' })).toBeInTheDocument();
  });
});
