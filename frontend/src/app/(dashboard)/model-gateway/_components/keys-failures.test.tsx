/** What the key dialogs say when the identity service could not finish a change. */
import { describe, expect, it, vi } from 'vitest';
import { fireEvent, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { renderWithProviders } from '@keelgate/test-utils';
import { EditScopesModal } from './edit-scopes-modal';
import { KeysTab } from './keys-tab';

const revokeToken = vi.fn();
vi.mock('next/navigation', () => ({ useRouter: () => ({ refresh: vi.fn() }) }));
vi.mock('../_actions/tokens', () => ({
  createToken: vi.fn(),
  updateTokenScopes: vi.fn(),
  revokeToken: (id: string) => revokeToken(id),
}));

const PAT = {
  id: 'k1',
  name: 'ci-bot',
  scopes: ['inference:chat'],
  created_at: '2026-01-01T00:00:00Z',
  expires_at: '2099-01-01T00:00:00Z',
  revoked_at: null,
};

const save = (status: number, message: string) => {
  renderWithProviders(
    <EditScopesModal
      pat={PAT}
      availableScopes={['inference:chat']}
      onClose={vi.fn()}
      onUpdated={vi.fn()}
      update={async () => ({ ok: false, status, message })}
    />,
  );
  fireEvent.click(screen.getByRole('button', { name: 'Save permissions' }));
};

describe('a scope change that did not finish', () => {
  it('says the key may now have none', async () => {
    save(503, 'unavailable');
    expect(
      await screen.findByText(
        'The permissions were not saved. The key may have no permissions until you try again.',
      ),
    ).toBeVisible();
    // What the person chose is kept.
    expect(screen.getByRole('dialog')).toBeVisible();
  });

  it('shows any other refusal as the service words it', async () => {
    save(403, 'You cannot grant that permission.');
    expect(await screen.findByText('You cannot grant that permission.')).toBeVisible();
  });
});

/** Revokes the one key of the list, with the service answering `status`. */
async function revoke(status: number, message: string) {
  revokeToken.mockResolvedValue({ ok: false, status, message });
  // Radix leaves `pointer-events: none` on the body of a dialog the last test unmounted.
  const user = userEvent.setup({ pointerEventsCheck: 0 });
  renderWithProviders(
    <KeysTab initialTokens={[PAT]} initialError={null} effectiveScopes={[]} usageStats={[]} />,
  );
  await user.click(screen.getByRole('button', { name: 'Actions for ci-bot' }));
  await user.click(screen.getByRole('menuitem', { name: 'Revoke key' }));
  await user.click(screen.getByRole('button', { name: 'Revoke key' }));
}

describe('a revoke that did not finish', () => {
  it('says the key may still work, and keeps the dialog to try again', async () => {
    await revoke(503, 'unavailable');
    expect(
      await screen.findByText('The key was not fully revoked and may still work. Try again.'),
    ).toBeVisible();
    expect(screen.getByRole('button', { name: 'Revoke key' })).toBeEnabled();
    expect(revokeToken).toHaveBeenCalledWith('k1');
  });

  it('shows any other refusal as the service words it', async () => {
    await revoke(404, 'No such key.');
    expect(await screen.findByText('No such key.')).toBeVisible();
  });
});
