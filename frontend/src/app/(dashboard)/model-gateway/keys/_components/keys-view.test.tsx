import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { renderWithProviders } from '@keelgate/test-utils';
import { PreferencesProvider } from '../../../_preferences/preferences-context';
import { PREFERENCE_DEFAULTS } from '../../../_preferences/preferences.schema';
import { stubViewport } from '../../_components/set-viewport';
import { KeysView, type KeyRow, type KeysViewProps } from './keys-view';

const DAY_MS = 86_400_000;
const inDays = (days: number) => new Date(Date.now() + days * DAY_MS).toISOString();

const key = (over: Partial<KeyRow> = {}): KeyRow => ({
  id: 'k1',
  name: 'ci-bot',
  scopes: ['inference:chat', 'inference:embeddings', 'inference:models:read'],
  created_at: '2026-01-01T00:00:00Z',
  expires_at: inDays(100),
  revoked_at: null,
  requests: 48_200,
  lastUsedAt: inDays(0),
  ...over,
});

const SIX = [
  key(),
  key({ id: 'k2', name: 'soon', expires_at: inDays(4.5) }),
  key({ id: 'k3', name: 'old', revoked_at: inDays(-3) }),
  key({ id: 'k4', name: 'lapsed', expires_at: inDays(-3) }),
  key({ id: 'k5', name: 'five' }),
  key({ id: 'k6', name: 'six', requests: 0, lastUsedAt: undefined }),
];

function view(over: Partial<KeysViewProps> = {}) {
  const props: KeysViewProps = {
    keys: [key()],
    error: null,
    revokingId: null,
    onCreate: vi.fn(),
    onRevoke: vi.fn(),
    onEditScopes: vi.fn(),
    onRetry: vi.fn(),
    ...over,
  };
  renderWithProviders(
    <PreferencesProvider initialPreferences={PREFERENCE_DEFAULTS}>
      <KeysView {...props} />
    </PreferencesProvider>,
  );
  return props;
}

/** The names of the menu's entries, opened from the key's row. */
async function menuOf(name: string) {
  const user = userEvent.setup();
  await user.click(screen.getByRole('button', { name: `Actions for ${name}` }));
  return within(screen.getByRole('menu'))
    .getAllByRole('menuitem')
    .map((item) => item.textContent);
}

beforeEach(() => stubViewport(true));
afterEach(() => vi.restoreAllMocks());

describe('the key table', () => {
  it('lists what a key may do, how much it is used and when it ends', () => {
    view();
    const row = screen.getAllByRole('row')[1]!;
    for (const text of ['ci-bot', 'Active', 'chat, embeddings +1', '48.2K', 'Today']) {
      expect(within(row).getByText(text)).toBeInTheDocument();
    }
  });

  it('says how many days a key has left when the end is near', () => {
    view({ keys: [key({ expires_at: inDays(4.5) })] });
    expect(screen.getByText('Expires in 5 days')).toBeInTheDocument();
  });

  it('offers search and state filters from six keys on, for the states there are', () => {
    view({ keys: SIX });
    expect(screen.getByRole('textbox', { name: 'Search keys…' })).toBeInTheDocument();
    const filters = screen.getByRole('group', { name: 'Filter keys by status' });
    expect(
      within(filters)
        .getAllByRole('button')
        .map((b) => b.textContent),
    ).toEqual(['All6', 'Active4', 'Expired1', 'Revoked1']);
  });

  it('offers neither below six keys', () => {
    view({ keys: SIX.slice(0, 5) });
    expect(screen.queryByRole('textbox')).not.toBeInTheDocument();
    expect(screen.queryByRole('group', { name: /Filter keys/ })).not.toBeInTheDocument();
  });

  it('narrows to a state', async () => {
    const user = userEvent.setup();
    view({ keys: SIX });
    await user.click(screen.getByRole('button', { name: /^Revoked/ }));
    expect(screen.getAllByRole('row')).toHaveLength(2);
    expect(screen.getByText('old')).toBeInTheDocument();
  });
});

describe('the key menu', () => {
  it('offers the logs, the permissions and revoking for a key in use', async () => {
    view();
    expect(await menuOf('ci-bot')).toEqual(['View logs', 'Edit permissions', 'Revoke key']);
  });

  it.each([
    ['revoked', { revoked_at: inDays(-1) }],
    ['expired', { expires_at: inDays(-1) }],
  ])('offers only the logs for a %s key', async (_, over) => {
    view({ keys: [key(over)] });
    expect(await menuOf('ci-bot')).toEqual(['View logs']);
  });

  it('hands the key to revoke and to edit, and links its logs', async () => {
    const user = userEvent.setup();
    const props = view();
    await menuOf('ci-bot');
    expect(screen.getByRole('menuitem', { name: 'View logs' })).toHaveAttribute(
      'href',
      '/model-gateway/logs?key=k1',
    );
    await user.click(screen.getByRole('menuitem', { name: 'Revoke key' }));
    expect(props.onRevoke).toHaveBeenCalledWith(expect.objectContaining({ id: 'k1' }));
    await menuOf('ci-bot');
    await user.click(screen.getByRole('menuitem', { name: 'Edit permissions' }));
    expect(props.onEditScopes).toHaveBeenCalledWith(expect.objectContaining({ id: 'k1' }));
  });
});

describe('states', () => {
  it('invites to create the first key, with the way to set up a tool', async () => {
    const user = userEvent.setup();
    const props = view({ keys: [] });
    expect(screen.getByText('No API keys yet')).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'How to set up a tool' })).toHaveAttribute(
      'href',
      '/model-gateway/setup',
    );
    // One button, not one more in the page header.
    await user.click(screen.getByRole('button', { name: 'Create key' }));
    expect(props.onCreate).toHaveBeenCalled();
  });

  it('says the keys did not load, and tries again', async () => {
    const user = userEvent.setup();
    const props = view({ keys: [], error: 'Session expired. Please sign in again.' });
    expect(screen.getByRole('alert')).toHaveTextContent('Keys did not load');
    expect(screen.queryByText('No API keys yet')).not.toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Try again' }));
    expect(props.onRetry).toHaveBeenCalled();
  });

  it('counts model calls only, so a key without them does not read as unused', () => {
    view({ keys: [key({ requests: 0, lastUsedAt: undefined })] });
    expect(screen.getByRole('columnheader', { name: /Last model call/ })).toBeInTheDocument();
    expect(screen.queryByText(/last used|never used/i)).not.toBeInTheDocument();
  });

  it('says a figure is not available where the usage did not load', () => {
    view({ keys: [key({ requests: undefined, lastUsedAt: null })] });
    expect(screen.getAllByText('Not available')).toHaveLength(2);
  });
});

describe('on a phone', () => {
  beforeEach(() => stubViewport(false));

  it('lists a key with its status and use, and opens to every permission', async () => {
    const user = userEvent.setup();
    view();
    expect(screen.queryByRole('table')).not.toBeInTheDocument();
    expect(screen.getByText('48.2K model calls, last one today')).toBeInTheDocument();
    expect(screen.queryByText('inference:models:read')).not.toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Permissions of ci-bot' }));
    expect(screen.getByText('inference:models:read')).toBeInTheDocument();
  });

  it('keeps the menu apart from the row', async () => {
    view();
    expect(await menuOf('ci-bot')).toContain('Revoke key');
    expect(screen.queryByText('inference:models:read')).not.toBeInTheDocument();
  });
});
