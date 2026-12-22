import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { renderWithProviders } from '@keelgate/test-utils';
import { KeysView } from './keys-view';
import type { PATViewModel } from './keys-view';
import { stubViewport } from './set-viewport';

const key = (over: Partial<PATViewModel> = {}): PATViewModel => ({
  id: 'k1',
  name: 'ci-bot',
  scopes: ['inference:chat'],
  created_at: '2026-01-01T00:00:00Z',
  expires_at: '2099-01-01T00:00:00Z',
  revoked_at: null,
  requests: 1200,
  lastUsed: 'Jul 1, 2026',
  ...over,
});

function renderView(over: Partial<Parameters<typeof KeysView>[0]> = {}) {
  const props = {
    keys: [key()],
    error: null,
    revokingId: null,
    onCreate: vi.fn(),
    onRevoke: vi.fn(),
    onEditScopes: vi.fn(),
    ...over,
  };
  renderWithProviders(<KeysView {...props} />);
  return props;
}

afterEach(() => vi.restoreAllMocks());

describe('KeysView', () => {
  beforeEach(() => stubViewport(true));

  it('leads with the figures that say whether a key is in use', () => {
    renderView();
    expect(screen.getByText('Requests')).toBeInTheDocument();
    expect(screen.getByText('1.2K')).toBeInTheDocument();
    expect(screen.getByText('Active')).toBeInTheDocument();
  });

  it('names a revoked and an expired key by state and disables editing them', () => {
    renderView({
      keys: [
        key({ id: 'k2', name: 'old', revoked_at: '2026-02-01T00:00:00Z' }),
        key({ id: 'k3', name: 'lapsed', expires_at: '2020-01-01T00:00:00Z' }),
      ],
    });
    expect(screen.getByText('Revoked')).toBeInTheDocument();
    expect(screen.getByText('Expired')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Edit permissions for old' })).toBeDisabled();
    expect(screen.getByRole('button', { name: 'Edit permissions for lapsed' })).toBeDisabled();
  });

  it('hands the key to the revoke and edit callbacks', async () => {
    const props = renderView();
    await userEvent.click(screen.getByRole('button', { name: 'Revoke key ci-bot' }));
    expect(props.onRevoke).toHaveBeenCalledWith(expect.objectContaining({ id: 'k1' }));
    await userEvent.click(screen.getByRole('button', { name: 'Edit permissions for ci-bot' }));
    expect(props.onEditScopes).toHaveBeenCalledWith(expect.objectContaining({ id: 'k1' }));
  });

  it('links each key to its logs', () => {
    renderView();
    expect(screen.getByRole('link', { name: 'View logs for ci-bot' })).toHaveAttribute(
      'href',
      '/model-gateway/logs?key=k1',
    );
  });

  it('shows the spend against the limit with the share used', () => {
    renderView({ keys: [key({ spend: 90, spendLimit: 100 })] });
    expect(screen.getByText('$90.00 / $100.00')).toBeInTheDocument();
    expect(screen.getByText('90%')).toBeInTheDocument();
  });

  it('offers to create the first key when there are none, and shows an error instead of an empty state', async () => {
    const props = renderView({ keys: [] });
    await userEvent.click(screen.getByRole('button', { name: 'Create your first key' }));
    expect(props.onCreate).toHaveBeenCalled();
  });

  it('reports a load error in place of the list', () => {
    renderView({ keys: [], error: 'Session expired. Please sign in again.' });
    expect(screen.getByText('Session expired. Please sign in again.')).toBeInTheDocument();
    expect(screen.queryByText('No API keys yet')).not.toBeInTheDocument();
  });
});

describe('KeysView on a phone', () => {
  beforeEach(() => stubViewport(false));

  it('uses the larger icon buttons and a 40 px create button', () => {
    renderView();
    const edit = screen.getByRole('button', { name: 'Edit permissions for ci-bot' });
    // Hades `icon` is h-9 w-9, `icon-sm` is h-7 w-7.
    expect(edit.className).toContain('h-9');
    expect(screen.getByRole('button', { name: /Create key/ }).className).toContain('h-10');
  });
});
