import { describe, expect, it, vi } from 'vitest';
import { fireEvent, screen } from '@testing-library/react';
import { renderWithProviders } from '@keelgate/test-utils';
import type { Grant } from '../_types';
import { GrantDetailModal } from './grant-detail-modal';

const agentId = 'agent:keelgate-tenant-example/ci-failure-investigator';

const grant: Grant = {
  id: 'g1',
  tenant_id: 'example',
  principal_type: 'AGENT',
  principal_id: agentId,
  scopes: ['inference:invoke', 'connection:github:metadata:read'],
  budget: { limit_usd: 200, reset_cadence: 'weekly', per_run_limit_usd: 5 },
  created_at: '2026-09-29T00:00:00Z',
};

const AGENT = { primary: 'ci-failure-investigator', rawId: agentId };
const PERSON = { primary: 'Dev', email: 'dev@example.com', rawId: 'abc' };
const personGrant: Grant = { ...grant, principal_type: 'HUMAN', principal_id: 'abc' };

function render(props: Partial<Parameters<typeof GrantDetailModal>[0]> = {}) {
  renderWithProviders(
    <GrantDetailModal grant={grant} identity={AGENT} onClose={vi.fn()} {...props} />,
  );
}

describe('GrantDetailModal', () => {
  it('names the principal, with its type under it, and shows every scope', () => {
    render();
    expect(screen.getByRole('heading', { name: 'ci-failure-investigator' })).toBeInTheDocument();
    expect(screen.getByText('Agent')).toBeInTheDocument();
    expect(screen.getByText(agentId)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Copy Principal ID' })).toBeInTheDocument();
    expect(screen.getByText('$200.00 a week')).toBeInTheDocument();
    expect(screen.getByText('$5.00 a run')).toBeInTheDocument();
    expect(
      screen.getByRole('button', { name: 'Copy connection:github:metadata:read' }),
    ).toBeInTheDocument();
  });

  it('says where an agent grant is changed, and offers no change of its own', () => {
    render({ canRevoke: true, canBudget: true });
    expect(screen.getByText(/belongs to an agent\. Change it on the agent/)).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Open agent' })).toHaveAttribute(
      'href',
      '/agents/ci-failure-investigator',
    );
    expect(screen.queryByRole('button', { name: 'Revoke' })).toBeNull();
    expect(screen.queryByRole('button', { name: 'Edit budget' })).toBeNull();
  });

  it('offers a person’s grant to revoke and to budget', () => {
    const onRevoke = vi.fn();
    render({
      grant: personGrant,
      identity: PERSON,
      canRevoke: true,
      canBudget: true,
      onRevoke,
    });
    expect(screen.getByText('Person')).toBeInTheDocument();
    expect(screen.getByText('dev@example.com')).toBeInTheDocument();
    expect(screen.queryByRole('link')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'Revoke' }));
    expect(onRevoke).toHaveBeenCalled();
    expect(screen.getByRole('button', { name: 'Edit budget' })).toBeEnabled();
  });

  it('keeps the actions in view, disabled and explained, without the permissions', () => {
    render({ grant: personGrant, identity: PERSON });
    expect(screen.getByRole('button', { name: 'Revoke' })).toBeDisabled();
    expect(screen.getByRole('button', { name: 'Edit budget' })).toBeDisabled();
    expect(screen.getByText(/platform:grants:write.*platform:budgets:write/)).toBeInTheDocument();
  });

  it('says so when there is no budget', () => {
    render({ grant: { ...grant, budget: null } });
    expect(screen.getByText('None')).toBeInTheDocument();
  });
});
