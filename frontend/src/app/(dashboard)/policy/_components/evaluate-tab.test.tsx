import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { renderWithProviders } from '@keelgate/test-utils';
import { VIEWPORT, setViewportWidth } from '@keelgate/test-utils/viewport';
import { fetchPolicyScopesExplain, simulatePolicyCheck } from '../_services/policy-client';
import { EvaluateTab } from './evaluate-tab';
import type { ScopesExplainResponse } from '../_types';

vi.mock('next/navigation', () => ({ useRouter: () => ({ refresh: vi.fn() }) }));
vi.mock('../_services/policy-client', () => ({
  simulatePolicyCheck: vi.fn(),
  fetchPolicyScopesExplain: vi.fn(),
}));

const EXPLAIN: ScopesExplainResponse = {
  principal_type: 'HUMAN',
  principal_id: 'usr_me',
  tenant_id: 't',
  from_roles: [{ role: 'ml-engineer', scopes: ['agents:read', 'agents:write'] }],
  from_grants: [{ grant_id: 'g1', scopes: ['agents:read'] }],
  effective_scopes: ['agents:read', 'agents:write'],
  evaluated_at: '2026-10-01T00:00:00Z',
};

const ROLES = [{ role: 'ml-engineer', scopes: ['agents:read', 'agents:write'] }];

function render(props: Partial<Parameters<typeof EvaluateTab>[0]> = {}) {
  renderWithProviders(
    <EvaluateTab
      initialExplain={EXPLAIN}
      availableScopes={['agents:write', 'mcp:github:issues:read']}
      roles={ROLES}
      initialError={null}
      {...props}
    />,
  );
}

const checkId = () => screen.getAllByLabelText('Principal ID')[0]!;
const who = () => screen.getAllByLabelText('Who')[0]!;
const check = () => screen.getByRole('button', { name: 'Check' });
const ask = (scope: string) => {
  fireEvent.change(checkId(), { target: { value: ' usr_7 ' } });
  fireEvent.change(screen.getByLabelText('Scope'), { target: { value: scope } });
  fireEvent.click(check());
};

beforeEach(() => setViewportWidth(VIEWPORT.desktop));
afterEach(() => vi.clearAllMocks());

describe('Can someone do something?', () => {
  it('asks nothing until it knows who and what', () => {
    render();
    expect(check()).toBeDisabled();
  });

  it('answers Denied with the missing scope and who holds it', async () => {
    vi.mocked(simulatePolicyCheck).mockResolvedValue({
      data: { allow: false, reason: 'deny:no_matching_grant' },
      error: null,
    });
    render();
    ask('agents:write');
    expect(await screen.findByText('Denied')).toBeInTheDocument();
    expect(
      screen.getByText(
        'No grant of this person holds agents:write. Roles that hold it: ml-engineer.',
      ),
    ).toBeInTheDocument();
    expect(simulatePolicyCheck).toHaveBeenCalledWith({
      principal_type: 'HUMAN',
      principal_id: 'usr_7',
      roles: undefined,
      resource: { type: 'agents', path: undefined },
      action: 'write',
    });
  });

  it('sends the chosen role and the whole path, and drops the answer on a change', async () => {
    vi.mocked(simulatePolicyCheck).mockResolvedValue({
      data: { allow: true, reason: 'role:ml-engineer' },
      error: null,
    });
    render();
    fireEvent.change(screen.getByLabelText('With role'), { target: { value: 'ml-engineer' } });
    ask('mcp:github:issues:read');
    expect(await screen.findByText('Allowed')).toBeInTheDocument();
    expect(vi.mocked(simulatePolicyCheck).mock.calls[0]![0]).toMatchObject({
      roles: ['ml-engineer'],
      resource: { type: 'mcp', path: ['github', 'issues'] },
      action: 'read',
    });
    fireEvent.change(checkId(), { target: { value: 'usr_8' } });
    expect(screen.queryByText('Allowed')).toBeNull();
  });

  it('offers a role for a person only', () => {
    render();
    fireEvent.change(who(), { target: { value: 'AGENT' } });
    expect(screen.queryByLabelText('With role')).toBeNull();
    expect(within(who()).queryByRole('option', { name: 'API key' })).toBeNull();
  });

  it('says why there is nothing to check without the vocabulary', () => {
    render({ availableScopes: [] });
    expect(screen.getByText(/vocabulary did not load/)).toBeInTheDocument();
  });
});

describe('What can someone do?', () => {
  it('lists each scope with where it comes from', () => {
    render();
    const row = screen.getByRole('row', { name: /agents:read/ });
    expect(row).toHaveTextContent('Role ml-engineer, Direct grant');
    expect(screen.getByText('2 scopes')).toBeInTheDocument();
  });

  it('says that only grants show for someone else', async () => {
    vi.mocked(fetchPolicyScopesExplain).mockResolvedValue({
      data: {
        ...EXPLAIN,
        principal_id: 'usr_7',
        from_roles: [],
        effective_scopes: ['agents:read'],
      },
      error: null,
    });
    render();
    fireEvent.change(screen.getAllByLabelText('Principal ID')[1]!, {
      target: { value: 'usr_7' },
    });
    fireEvent.click(screen.getByRole('button', { name: 'Look up' }));
    await waitFor(() => expect(fetchPolicyScopesExplain).toHaveBeenCalledWith('HUMAN', 'usr_7'));
    expect(
      await screen.findByText(/1 scope, from grants\. Sign-in roles are known only for you\./),
    ).toBeInTheDocument();
  });

  it('offers to try again when the scopes did not load', async () => {
    vi.mocked(fetchPolicyScopesExplain).mockResolvedValue({ data: EXPLAIN, error: null });
    render({ initialExplain: null, initialError: 'Your scopes did not load.' });
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
    await waitFor(() =>
      expect(fetchPolicyScopesExplain).toHaveBeenCalledWith(undefined, undefined),
    );
    expect(await screen.findByText('2 scopes')).toBeInTheDocument();
  });

  it('shows rows below the width a table needs', () => {
    setViewportWidth(VIEWPORT.phone);
    render();
    expect(screen.queryByRole('table')).toBeNull();
    expect(screen.getByText('agents:write', { selector: 'p' })).toBeInTheDocument();
  });
});
