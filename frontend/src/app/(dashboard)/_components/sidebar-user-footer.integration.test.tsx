/**
 * Integration tests for SidebarUserFooter.
 *
 * Strategy:
 * - `./permissions-provider` is vi.mock'd so `useSession` returns controllable
 *   user state. `next/navigation`'s `useRouter` is mocked so "View profile"
 *   navigation is assertable without a real router.
 * - The component picks its shell (desktop side flyout vs. mobile
 *   `BottomSheet`) via `window.matchMedia('(min-width: 768px)')`. The global
 *   test stub (`src/test-utils/setup.ts`) always reports `matches: false`, so
 *   by default every test here exercises the *mobile* sheet — matching most
 *   of this suite. A `installDesktopMatchMedia` helper (mirroring the
 *   pattern in `sidebar-state.test.tsx`) drives the desktop flyout tests.
 */
import { describe, it, expect, vi, afterEach } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { renderWithProviders } from '@keelgate/test-utils';
import { APP_ROUTES } from '@keelgate/lib/routing/routes';
import { shortVersion, SidebarUserFooter } from './sidebar-user-footer';

// ── Module mocks ──────────────────────────────────────────────────────────────

const { DEFAULT_SESSION, pushMock } = vi.hoisted(() => ({
  DEFAULT_SESSION: {
    scopes: [],
    user: { sub: 'user-test-123', email: 'dev@keelgate.test', name: 'Dev User' },
    loaded: true,
  },
  pushMock: vi.fn(),
}));

vi.mock('./permissions-provider', async (importOriginal) => ({
  ...(await importOriginal<typeof import('./permissions-provider')>()),
  useSession: vi.fn().mockReturnValue(DEFAULT_SESSION),
}));

vi.mock('next/navigation', () => ({
  useRouter: () => ({ push: pushMock }),
}));

vi.mock('@keelgate/lib/tenant-switch', () => ({
  startTenantSwitch: vi.fn(),
  onTenantSwitch: () => () => {},
}));

import { useSession } from './permissions-provider';
import { startTenantSwitch } from '@keelgate/lib/tenant-switch';

afterEach(() => {
  vi.mocked(useSession).mockReturnValue(DEFAULT_SESSION);
  pushMock.mockClear();
});

// ── Helpers ───────────────────────────────────────────────────────────────────

function renderFooter() {
  return renderWithProviders(<SidebarUserFooter />);
}

/** Installs a controllable `matchMedia` so the desktop flyout renders instead
 *  of the mobile sheet. Restores the original afterwards. */
function installDesktopMatchMedia() {
  const original = window.matchMedia;
  window.matchMedia = ((query: string) => ({
    matches: query === '(min-width: 768px)',
    media: query,
    onchange: null,
    addEventListener: () => {},
    removeEventListener: () => {},
    addListener: () => {},
    removeListener: () => {},
    dispatchEvent: () => false,
  })) as unknown as typeof window.matchMedia;
  return () => {
    window.matchMedia = original;
  };
}

// ── Tests ─────────────────────────────────────────────────────────────────────

describe('SidebarUserFooter', () => {
  it('renders the user name on one row, and names the account by name and email', () => {
    renderFooter();
    expect(screen.getByText('Dev User')).toBeInTheDocument();
    expect(screen.queryByText('dev@keelgate.test')).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Dev User, dev@keelgate.test' })).toBeInTheDocument();
  });

  it('shows "Loading…" before the session is loaded (user is null)', () => {
    vi.mocked(useSession).mockReturnValueOnce({ scopes: [], user: null, loaded: false });
    renderFooter();
    // Both the name and email fall back to "Loading…" when there's no user.
    expect(screen.getAllByText('Loading…').length).toBeGreaterThan(0);
  });

  it('does not duplicate the email when the user has no display name', async () => {
    vi.mocked(useSession).mockReturnValue({
      scopes: [],
      user: { sub: 'anon-sub', email: 'anon@keelgate.test', name: '' },
      loaded: true,
    });
    const user = userEvent.setup();
    renderFooter();

    // The email renders with a zero-width space after '@' (soft wrap hint),
    // so match loosely rather than on the literal string.
    const emailPattern = /anon@​?keelgate\.test/;

    // Trigger: a single email line, no separate bold name row.
    expect(screen.getAllByText(emailPattern)).toHaveLength(1);

    // Identity panel: same — "Signed in as" + email only, no name row.
    await user.click(screen.getByRole('button', { name: emailPattern }));
    expect(screen.getByText('Signed in as')).toBeInTheDocument();
    expect(screen.getAllByText(emailPattern)).toHaveLength(2);
  });

  describe('mobile (BottomSheet)', () => {
    it('opens the sheet with identity and menu items when the trigger is clicked', async () => {
      const user = userEvent.setup();
      renderFooter();
      await user.click(screen.getByRole('button', { name: /Dev User/ }));

      expect(screen.getByText('Signed in as')).toBeInTheDocument();
      expect(screen.getByRole('button', { name: /View profile/ })).toBeInTheDocument();
      expect(screen.getByRole('button', { name: /Log out/ })).toBeInTheDocument();
      // The sheet is a dialog without a menu: its rows are plain buttons.
      expect(screen.queryByRole('menuitem')).not.toBeInTheDocument();
    });

    it('navigates to the profile page and closes when View profile is selected', async () => {
      const user = userEvent.setup();
      renderFooter();
      await user.click(screen.getByRole('button', { name: /Dev User/ }));
      await user.click(screen.getByRole('button', { name: /View profile/ }));

      expect(pushMock).toHaveBeenCalledWith(APP_ROUTES.profile);
      await waitFor(() => {
        expect(screen.queryByText('Signed in as')).not.toBeInTheDocument();
      });
    });

    it('shows a confirm step before logging out, cancellable', async () => {
      const user = userEvent.setup();
      renderFooter();
      await user.click(screen.getByRole('button', { name: /Dev User/ }));
      await user.click(screen.getByRole('button', { name: /^Log out$/ }));

      expect(screen.getByText('Log out of Keelgate?')).toBeInTheDocument();
      const dialog = screen.getByRole('dialog');
      await user.click(within(dialog).getByRole('button', { name: 'Cancel' }));

      expect(screen.queryByText('Log out of Keelgate?')).not.toBeInTheDocument();
      expect(screen.getByRole('button', { name: /View profile/ })).toBeInTheDocument();
    });
  });

  describe('desktop (side flyout)', () => {
    it('opens a non-modal menu with role="menu" when the trigger is clicked', async () => {
      const restore = installDesktopMatchMedia();
      const user = userEvent.setup();
      renderFooter();
      await user.click(screen.getByRole('button', { name: /Dev User/ }));

      const menu = screen.getByRole('menu', { name: 'Account' });
      expect(within(menu).getByRole('menuitem', { name: /View profile/ })).toBeInTheDocument();
      expect(within(menu).getByRole('menuitem', { name: /Log out/ })).toBeInTheDocument();
      restore();
    });

    it('has the theme switch in the menu, between the profile and log out, reachable by arrow keys', async () => {
      const restore = installDesktopMatchMedia();
      const user = userEvent.setup();
      renderFooter();
      await user.click(screen.getByRole('button', { name: /Dev User/ }));

      const menu = screen.getByRole('menu', { name: 'Account' });
      const items = within(menu)
        .getAllByRole('menuitem')
        .map((el) => el.textContent);
      expect(items).toEqual(['View profile', 'Switch to light theme', 'Log out']);

      // The menu focuses its first item in the next frame. A key before that would lose the focus again.
      await waitFor(() =>
        expect(screen.getByRole('menuitem', { name: 'View profile' })).toHaveFocus(),
      );
      await user.keyboard('{ArrowDown}');
      expect(screen.getByRole('menuitem', { name: 'Switch to light theme' })).toHaveFocus();
      restore();
    });

    it('closes on outside click', async () => {
      const restore = installDesktopMatchMedia();
      const user = userEvent.setup();
      renderFooter();
      await user.click(screen.getByRole('button', { name: /Dev User/ }));
      expect(screen.getByRole('menu', { name: 'Account' })).toBeInTheDocument();

      await user.click(document.body);
      expect(screen.queryByRole('menu', { name: 'Account' })).not.toBeInTheDocument();
      restore();
    });

    it('closes on Escape', async () => {
      const restore = installDesktopMatchMedia();
      const user = userEvent.setup();
      renderFooter();
      await user.click(screen.getByRole('button', { name: /Dev User/ }));
      expect(screen.getByRole('menu', { name: 'Account' })).toBeInTheDocument();

      await user.keyboard('{Escape}');
      expect(screen.queryByRole('menu', { name: 'Account' })).not.toBeInTheDocument();
      restore();
    });

    it('drops menu semantics and focuses Cancel when entering the confirm step', async () => {
      const restore = installDesktopMatchMedia();
      const user = userEvent.setup();
      renderFooter();
      await user.click(screen.getByRole('button', { name: /Dev User/ }));
      await user.click(screen.getByRole('menuitem', { name: /^Log out$/ }));

      // A confirm step isn't menu navigation — the container stops being a
      // role="menu" and the actions are plain buttons, not menuitems.
      expect(screen.queryByRole('menu', { name: 'Account' })).not.toBeInTheDocument();
      expect(screen.queryByRole('menuitem')).not.toBeInTheDocument();

      const cancelButton = screen.getByRole('button', { name: 'Cancel' });
      await waitFor(() => expect(cancelButton).toHaveFocus());
      restore();
    });
  });
});

describe('SidebarUserFooter tenants', () => {
  const TWO = {
    ...DEFAULT_SESSION,
    tenants: [
      { id: 'example', displayName: 'Example Platform', active: true },
      { id: 'example-data', displayName: 'Example Data', active: false },
    ],
  };

  async function openMenu() {
    const user = userEvent.setup();
    renderFooter();
    await user.click(screen.getByRole('button', { name: /dev@keelgate\.test/ }));
    return user;
  }

  it('shows no tenant section for a single tenant', async () => {
    vi.mocked(useSession).mockReturnValue({
      ...DEFAULT_SESSION,
      tenants: [TWO.tenants[0]!],
    });
    await openMenu();
    expect(screen.queryByText('Tenant')).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Example Platform' })).not.toBeInTheDocument();
  });

  it('lists every tenant in the menu and marks the active one', async () => {
    vi.mocked(useSession).mockReturnValue(TWO);
    await openMenu();

    expect(screen.getByRole('button', { name: 'Example Platform' })).toHaveAttribute(
      'aria-current',
      'true',
    );
    expect(screen.getByRole('button', { name: 'Example Data' })).not.toHaveAttribute(
      'aria-current',
    );
  });

  it('describes the desktop menu by the identity block, not the tenant list', async () => {
    vi.mocked(useSession).mockReturnValue(TWO);
    const restore = installDesktopMatchMedia();
    try {
      await openMenu();
      const menu = screen.getByRole('menu', { name: 'Account' });
      const description = document.getElementById(menu.getAttribute('aria-describedby') ?? '');
      expect(description).toHaveTextContent('Signed in as');
      expect(description).not.toHaveTextContent('Example Data');
    } finally {
      restore();
    }
  });

  it('starts a switch to the chosen tenant from the current path', async () => {
    vi.mocked(useSession).mockReturnValue(TWO);
    vi.mocked(startTenantSwitch).mockResolvedValue();
    const user = await openMenu();

    await user.click(screen.getByRole('button', { name: 'Example Data' }));

    expect(startTenantSwitch).toHaveBeenCalledWith({
      email: 'dev@keelgate.test',
      tenantId: 'example-data',
      returnPath: '/',
    });
  });

  it.each([
    ['rejects', () => Promise.reject(new Error('discovery failed'))],
    [
      'throws before it starts',
      () => {
        throw new Error('no window');
      },
    ],
  ])('shows an error and re-enables the list when the switch %s', async (_, fail) => {
    vi.mocked(useSession).mockReturnValue(TWO);
    vi.mocked(startTenantSwitch).mockImplementation(fail);
    const user = await openMenu();

    await user.click(screen.getByRole('button', { name: 'Example Data' }));

    expect(await screen.findByRole('alert')).toHaveTextContent('Could not start the switch.');
    expect(screen.getByRole('button', { name: 'Example Data' })).toHaveAttribute(
      'aria-disabled',
      'false',
    );
  });

  it('clears the switch error when the menu opens again', async () => {
    vi.mocked(useSession).mockReturnValue(TWO);
    vi.mocked(startTenantSwitch).mockRejectedValue(new Error('discovery failed'));
    const user = await openMenu();
    await user.click(screen.getByRole('button', { name: 'Example Data' }));
    expect(await screen.findByRole('alert')).toBeInTheDocument();

    await user.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('alert')).not.toBeInTheDocument());
    await user.click(screen.getByRole('button', { name: /dev@keelgate\.test/ }));

    expect(await screen.findByRole('button', { name: 'Example Data' })).toBeInTheDocument();
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();
  });
});

describe('SidebarUserFooter tenant and version', () => {
  const user = { sub: 'u-1', email: 'dev@keelgate.test', name: 'Dev User' };
  const session = (tenantId?: string, active = true) =>
    vi.mocked(useSession).mockReturnValue({
      scopes: [],
      user,
      loaded: true,
      tenantId,
      tenants: [{ id: 't-1', displayName: 'Acme Platform', active }] as never,
    });

  it('names the tenant under the person, by its id when the eligible set leaves it out', () => {
    session('t-1');
    const { unmount } = renderWithProviders(<SidebarUserFooter />);
    expect(screen.getByText('Acme Platform')).toBeInTheDocument();
    unmount();
    session('tenant-old', false);
    renderWithProviders(<SidebarUserFooter />);
    expect(screen.getByText('tenant-old')).toBeInTheDocument();
  });

  it('shows the version in the menu, a commit by its first characters', async () => {
    session('t-1');
    const commit = 'bddeac7f00112233445566778899aabbccddeeff';
    renderWithProviders(<SidebarUserFooter version={commit} />);
    await userEvent.click(screen.getByRole('button', { name: /Dev User/ }));
    expect(screen.getByText('Version bddeac7')).toHaveAttribute('title', commit);
    expect(screen.getByRole('button', { name: 'Copy version' })).toBeInTheDocument();
  });

  it('leaves a release tag as it is', () => {
    expect(shortVersion('v0.5.0-rc.1')).toBe('v0.5.0-rc.1');
  });
});
