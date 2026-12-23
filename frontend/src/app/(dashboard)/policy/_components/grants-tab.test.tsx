import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { renderWithProviders } from '@keelgate/test-utils';
import { VIEWPORT, setViewportWidth } from '@keelgate/test-utils/viewport';
import { deleteGrantAction, revokeKeyAction, updateGrantBudgetAction } from '../_actions/grants';
import { GrantsTab } from './grants-tab';
import type { Grant } from '../_types';

const push = vi.fn();
vi.mock('next/navigation', () => ({ useRouter: () => ({ refresh: vi.fn(), push }) }));
vi.mock('../_actions/grants', () => ({
  createGrantAction: vi.fn(),
  deleteGrantAction: vi.fn(async () => ({ ok: true, data: undefined })),
  updateGrantBudgetAction: vi.fn(async () => ({ ok: true, data: {} })),
  revokeKeyAction: vi.fn(async () => ({ ok: true, data: undefined })),
  searchUsersAction: vi.fn(async () => ({ ok: true, data: [] })),
}));

const grant = (
  id: string,
  principal_type: Grant['principal_type'],
  principal_id: string,
  extra: Partial<Grant> = {},
): Grant => ({
  id,
  tenant_id: 't',
  principal_type,
  principal_id,
  scopes: ['agents:read'],
  created_at: '2026-10-01T00:00:00Z',
  ...extra,
});

const GRANTS: Grant[] = [
  grant('g1', 'HUMAN', 'usr_1', {
    budget: { limit_usd: 50, reset_cadence: 'monthly', per_run_limit_usd: 5 },
  }),
  grant('g2', 'AGENT', 'agent:acme/ci-bot'),
  grant('g3', 'SERVICE', 'trigger:5c0e9a14-7b3d-4a41-9c1e-000000000000'),
  grant('g4', 'PAT', 'pat_1'),
];

const ALL = ['platform:grants:read', 'platform:grants:write', 'platform:budgets:write'];

function render(scopes = ALL, props: Partial<Parameters<typeof GrantsTab>[0]> = {}) {
  return renderWithProviders(
    <GrantsTab
      initialGrants={GRANTS}
      availableScopes={['agents:read']}
      patAttribution={{}}
      userAttribution={{ usr_1: { id: 'usr_1', email: '', display_name: 'Maya Chen' } }}
      initialError={null}
      page={1}
      limit={50}
      total={GRANTS.length}
      counts={{ HUMAN: 1, AGENT: 1, SERVICE: 1, PAT: 1 }}
      {...props}
    />,
    { scopes },
  );
}

const menu = async (name: string) => {
  screen.getByRole('button', { name: `Actions for ${name}` }).focus();
  await userEvent.keyboard('{Enter}');
};

const row = (name: string) => screen.getByRole('row', { name: `Open grant for ${name}` });

afterEach(() => vi.clearAllMocks());

describe('the grants table', () => {
  beforeEach(() => setViewportWidth(VIEWPORT.desktop));

  it('names each principal and writes a budget on two lines', () => {
    render();
    expect(row('Maya Chen')).toHaveTextContent('$50.00 a month');
    expect(row('Maya Chen')).toHaveTextContent('$5.00 a run');
    expect(row('ci-bot')).toHaveTextContent('agent:acme/ci-bot');
    expect(row('Trigger 5c0e9a14')).toBeInTheDocument();
    expect(screen.queryByText(/·/)).toBeNull();
  });

  it('gives a person’s grant a menu and the others a link to their owner', () => {
    render();
    expect(screen.getAllByRole('button', { name: /^Actions for/ })).toHaveLength(1);
    expect(screen.getByRole('link', { name: 'Open agent' })).toHaveAttribute(
      'href',
      '/agents/ci-bot',
    );
    expect(screen.getByRole('link', { name: 'Open triggers' })).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Open API keys' })).toBeInTheDocument();
  });

  it('narrows by type on the server, and keeps the type across pages', () => {
    render(ALL, { type: 'HUMAN', total: 120 });
    fireEvent.click(screen.getByRole('button', { name: /^Agents/ }));
    expect(push).toHaveBeenLastCalledWith('?type=AGENT');
    fireEvent.click(screen.getByRole('button', { name: 'Next' }));
    expect(push).toHaveBeenLastCalledWith('?type=HUMAN&page=2');
    expect(screen.getByPlaceholderText('Search this page…')).toBeInTheDocument();
  });

  it('says who loses what before it revokes', async () => {
    render();
    await menu('Maya Chen');
    await userEvent.click(screen.getByRole('menuitem', { name: 'Revoke' }));
    expect(screen.getByRole('dialog')).toHaveTextContent(
      'Maya Chen loses these scopes, and so do agents acting for them',
    );
    expect(screen.getByRole('dialog')).toHaveTextContent('agents: read');
    expect(deleteGrantAction).not.toHaveBeenCalled();
    fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Revoke' }));
    await waitFor(() => expect(deleteGrantAction).toHaveBeenCalledWith('g1'));
  });

  it('saves the whole budget, and removes it with every limit off', async () => {
    render();
    await menu('Maya Chen');
    await userEvent.click(screen.getByRole('menuitem', { name: 'Edit budget' }));
    const dialog = within(screen.getByRole('dialog'));
    fireEvent.click(dialog.getByRole('switch', { name: 'Per-run limit' }));
    fireEvent.click(dialog.getByRole('button', { name: 'Save budget' }));
    await waitFor(() =>
      expect(updateGrantBudgetAction).toHaveBeenCalledWith('g1', {
        limit_usd: 50,
        reset_cadence: 'monthly',
      }),
    );
  });

  it('keeps revoke and budget in view, disabled, without the permissions', async () => {
    render(['platform:grants:read']);
    expect(screen.getByRole('button', { name: /create grant/i })).toBeDisabled();
    await menu('Maya Chen');
    for (const name of ['Edit budget', 'Revoke']) {
      expect(screen.getByRole('menuitem', { name })).toHaveAttribute('aria-disabled', 'true');
    }
    expect(screen.getByRole('menu')).toHaveTextContent('platform:grants:write');
  });
});

describe('the other layouts', () => {
  it('shows rows below the width a table needs, searched by name or type', () => {
    setViewportWidth(VIEWPORT.phone);
    render();
    expect(screen.queryByRole('table')).toBeNull();
    fireEvent.change(screen.getByRole('searchbox', { name: 'Search grants' }), {
      target: { value: 'api key' },
    });
    expect(screen.getByRole('button', { name: 'Open grant for pat_1' })).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Open grant for Maya Chen' })).toBeNull();
  });

  it('keeps the capitals of API keys when there are none', () => {
    setViewportWidth(VIEWPORT.phone);
    render(ALL, { initialGrants: [], total: 0, type: 'PAT' });
    expect(screen.getByText('No grants for API keys.')).toBeInTheDocument();
  });

  it('offers the first grant when there is none', () => {
    render(ALL, { initialGrants: [], total: 0 });
    expect(screen.getByRole('heading', { name: 'No grants yet' })).toBeInTheDocument();
  });

  it('says that the grants did not load', () => {
    render(ALL, {
      initialGrants: [],
      total: 0,
      initialError: 'The policy service did not answer.',
    });
    expect(screen.getByRole('alert')).toHaveTextContent('Grants did not load');
  });

  it('lists the grants without the vocabulary, but creates none', () => {
    render(ALL, { scopesError: 'The scope vocabulary did not load.' });
    expect(screen.getByRole('button', { name: /create grant/i })).toBeDisabled();
    expect(screen.getByRole('status')).toHaveTextContent('Grants cannot be created');
  });
});

describe('an API key’s grant', () => {
  beforeEach(() => setViewportWidth(VIEWPORT.desktop));

  it('lets an administrator revoke the key itself', async () => {
    render();
    fireEvent.click(row('pat_1'));
    fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Revoke key' }));
    expect(screen.getByRole('dialog')).toHaveTextContent('Revoke API key?');
    fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Revoke' }));

    await waitFor(() => expect(revokeKeyAction).toHaveBeenCalledWith('pat_1'));
    expect(deleteGrantAction).not.toHaveBeenCalled();
  });
});
