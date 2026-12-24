/**
 * Integration tests for DashboardHeader's mobile hamburger.
 *
 * `next/navigation` is mocked so `usePathname` is controllable. The header is
 * wrapped in a real `SidebarStateProvider` so the hamburger's wiring to the
 * shared open/close state is exercised end to end (toggle, aria-expanded, and
 * the accessible-label swap).
 */
import { afterEach, beforeEach, describe, it, expect, vi } from 'vitest';
import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { renderWithProviders } from '@keelgate/test-utils';
import { VIEWPORT, setViewportWidth } from '@keelgate/test-utils/viewport';
import { PreferencesProvider } from '../_preferences/preferences-context';
import { mergeWithDefaults } from '../_preferences/preferences.schema';
import { SidebarBrandHeader } from './sidebar-brand-header';
import { SidebarFooter } from './sidebar-footer';
import { SidebarStateProvider } from './sidebar-state';
import { DashboardHeader } from './dashboard-header';

vi.mock('next/navigation', () => ({
  usePathname: vi.fn().mockReturnValue('/'),
  useRouter: () => ({ push: vi.fn(), prefetch: vi.fn(), refresh: vi.fn() }),
}));

import { usePathname } from 'next/navigation';

beforeEach(() => {
  vi.mocked(usePathname).mockReturnValue('/');
});

function renderHeader(version?: string) {
  return renderWithProviders(
    <SidebarStateProvider>
      <DashboardHeader version={version} />
    </SidebarStateProvider>,
  );
}

describe('DashboardHeader version badge', () => {
  it('shows the version the image was built for, at the right of the top bar', () => {
    renderHeader('v0.5.0-rc.1');
    expect(screen.getByText('v0.5.0-rc.1')).toBeInTheDocument();
  });

  it('shows dev without a version', () => {
    renderHeader();
    expect(screen.getByText('dev')).toBeInTheDocument();
  });
});

describe('DashboardHeader beside the icon rail', () => {
  afterEach(() => vi.restoreAllMocks());

  function renderShell(collapsed: boolean) {
    return renderWithProviders(
      <PreferencesProvider initialPreferences={mergeWithDefaults({ sidebar: { collapsed } })}>
        <SidebarStateProvider>
          <SidebarBrandHeader />
          <DashboardHeader />
          <SidebarFooter />
        </SidebarStateProvider>
      </PreferencesProvider>,
    );
  }

  it('starts with the button that unfolds the sidebar, and the footer has none', () => {
    setViewportWidth(VIEWPORT.desktop);
    renderShell(true);
    const [unfold, ...others] = screen.getAllByRole('button', { name: 'Expand sidebar' });
    expect(others).toEqual([]);
    // Right after the logo and before the page's name.
    const logo = screen.getByRole('img', { name: 'Keelgate' });
    expect(logo.compareDocumentPosition(unfold!)).toBe(Node.DOCUMENT_POSITION_FOLLOWING);
    expect(unfold!.compareDocumentPosition(screen.getByText('Dashboard'))).toBe(
      Node.DOCUMENT_POSITION_FOLLOWING,
    );
  });

  it('keeps the focus on the button as the keyboard folds and unfolds the sidebar', async () => {
    setViewportWidth(VIEWPORT.desktop);
    const user = userEvent.setup();
    renderShell(false);
    screen.getByRole('button', { name: 'Collapse sidebar' }).focus();
    await user.keyboard('{Enter}');
    await waitFor(() =>
      expect(screen.getByRole('button', { name: 'Expand sidebar' })).toHaveFocus(),
    );
    await user.keyboard('{Enter}');
    await waitFor(() =>
      expect(screen.getByRole('button', { name: 'Collapse sidebar' })).toHaveFocus(),
    );
  });
});

describe('DashboardHeader hamburger', () => {
  it('renders the hamburger collapsed by default', () => {
    renderHeader();
    const button = screen.getByRole('button', { name: 'Open navigation' });
    expect(button).toHaveAttribute('aria-expanded', 'false');
  });

  it('opens the drawer state on click and swaps the accessible label', async () => {
    const user = userEvent.setup();
    renderHeader();

    await user.click(screen.getByRole('button', { name: 'Open navigation' }));

    const button = screen.getByRole('button', { name: 'Close navigation' });
    expect(button).toHaveAttribute('aria-expanded', 'true');
  });

  it('toggles back to closed on a second click', async () => {
    const user = userEvent.setup();
    renderHeader();

    await user.click(screen.getByRole('button', { name: 'Open navigation' }));
    await user.click(screen.getByRole('button', { name: 'Close navigation' }));

    expect(screen.getByRole('button', { name: 'Open navigation' })).toHaveAttribute(
      'aria-expanded',
      'false',
    );
  });
});
