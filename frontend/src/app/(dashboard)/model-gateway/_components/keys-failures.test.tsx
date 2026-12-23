/** What the key dialogs say when the identity service could not finish a change. */
import { describe, expect, it, vi } from 'vitest';
import { fireEvent, screen } from '@testing-library/react';
import { renderWithProviders } from '@keelgate/test-utils';
import { EditScopesModal } from './edit-scopes-modal';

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
