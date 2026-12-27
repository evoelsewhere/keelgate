/**
 * Integration tests for the top bar: where it says the viewer is, the pages of a place and how going
 * between them changes the address, the navigation button, and the button that unfolds the sidebar.
 * Which elements show at which width is decided by CSS (`Show`), so the tests check what is there.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { renderWithProviders } from '@keelgate/test-utils';
import { VIEWPORT, setViewportWidth } from '@keelgate/test-utils/viewport';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { PreferencesProvider } from '../_preferences/preferences-context';
import { mergeWithDefaults } from '../_preferences/preferences.schema';
import { DashboardHeader } from './dashboard-header';
import { SidebarBrandHeader } from './sidebar-brand-header';
import { SidebarStateProvider } from './sidebar-state';

vi.mock('next/navigation', () => ({
  usePathname: () => window.location.pathname,
  useSearchParams: () => new URLSearchParams(window.location.search),
  useRouter: () => ({ push: vi.fn(), prefetch: vi.fn() }),
}));

const ALL = ['agents:read', 'skills:read', 'triggers:read', 'platform:read', 'inference:list'];

afterEach(() => {
  vi.restoreAllMocks();
  window.history.replaceState(null, '', '/');
});

function renderAt(address: string, scopes = ALL) {
  window.history.replaceState(null, '', address);
  return renderWithProviders(
    <SidebarStateProvider>
      <DashboardHeader />
    </SidebarStateProvider>,
    { scopes },
  );
}

describe('the pages of a place', () => {
  const pages = (place: string) => screen.getByRole('navigation', { name: `${place} pages` });
  const labels = (place: string) =>
    within(pages(place))
      .getAllByRole('link')
      .map((link) => link.textContent);

  it('names the place, lists its pages and marks the one that is open', () => {
    renderAt('/policy/grants');
    expect(screen.getByText('Policy')).toBeInTheDocument();
    expect(labels('Policy')).toEqual([
      'Overview',
      'Grants',
      'Roles',
      'Vocabulary',
      'Routes',
      'Evaluate',
      'Applications',
    ]);
    expect(screen.getByRole('link', { name: 'Grants' })).toHaveAttribute('aria-current', 'page');
    expect(document.querySelectorAll('[aria-current]')).toHaveLength(1);
  });

  it('marks a page that shares its address by the query', () => {
    renderAt('/integrations?tab=connections');
    expect(screen.getByRole('link', { name: 'Connections' })).toHaveAttribute(
      'aria-current',
      'page',
    );
  });

  it('lists only pages the viewer may open, and none where one is left', () => {
    const { unmount } = renderAt('/integrations', ['platform:integrations:read']);
    expect(labels('Integrations')).toEqual(['Integrations', 'MCP servers']);
    unmount();
    renderAt('/integrations', []);
    expect(screen.queryByRole('navigation')).toBeNull();
  });

  it('leaves a page out that another page leads to, on that page too', () => {
    const { unmount } = renderAt('/catalogs', ['skills:read']);
    expect(labels('Skills & plugins')).toEqual(['Library', 'Bundles']);
    unmount();
    renderAt('/catalogs/sources', ['skills:read']);
    expect(labels('Skills & plugins')).toEqual(['Library', 'Bundles']);
    expect(document.querySelector('[aria-current]')).toBeNull();
  });

  it('says nothing where the heading of the page says it', () => {
    renderAt('/dashboard');
    expect(screen.queryByText('Dashboard')).toBeNull();
  });

  it('changes the address in place between pages that share it, keeps the query, and Back returns', async () => {
    renderAt('/triggers?window=7d');
    const before = window.history.length;
    // `false`: the browser and Next were told to leave the click alone.
    expect(fireEvent.click(screen.getByRole('link', { name: 'Deliveries' }))).toBe(false);
    expect(window.location.search).toBe('?window=7d&tab=deliveries');
    expect(window.history.length).toBe(before + 1);
    window.history.back();
    await waitFor(() => expect(window.location.search).toBe('?window=7d'));
  });

  it('leaves a click that opens a new tab to the browser', () => {
    renderAt('/triggers');
    fireEvent.click(screen.getByRole('link', { name: 'Deliveries' }), { metaKey: true });
    expect(window.location.search).toBe('');
  });
});

describe('a page beneath another', () => {
  it.each([
    [APP_ROUTES.factories.detail('4f1c9a27'), 'Factories', '/factories', 'Factory'],
    [APP_ROUTES.agents.detail('pr-summariser'), 'All agents', '/agents', 'pr-summariser'],
    [APP_ROUTES.integrations.detail('github-acme'), 'Integrations', '/integrations', 'github-acme'],
    [APP_ROUTES.mcpGateway.server('acme'), 'MCP servers', '/integrations?tab=mcp-servers', 'acme'],
    [APP_ROUTES.catalogs.bundle('review kit'), 'Bundles', '/catalogs?tab=bundles', 'review kit'],
    [
      APP_ROUTES.catalogs.skill('team', 'skills/react-expert'),
      'Skills & plugins',
      '/catalogs',
      'react-expert',
    ],
    [APP_ROUTES.catalogs.draft('d-1'), 'Skills & plugins', '/catalogs', 'Preview'],
    [APP_ROUTES.catalogs.source('acme'), 'Sources', '/catalogs/sources', 'acme'],
    [APP_ROUTES.integrations.githubCreated, 'Integrations', '/integrations', 'Connect GitHub'],
  ])('leads from %s back to %s', (address, up, href, name) => {
    renderAt(address);
    expect(screen.getByRole('link', { name: up })).toHaveAttribute('href', href);
    expect(screen.getByText(name)).toBeInTheDocument();
    expect(screen.queryByRole('navigation')).toBeNull();
  });

  it('says nothing on a page the navigation does not hold', () => {
    renderAt(APP_ROUTES.profile);
    expect(screen.queryByText(/profile/i)).toBeNull();
  });
});

describe('the navigation button', () => {
  it('opens and closes the drawer, and says which', async () => {
    const user = userEvent.setup();
    renderAt('/runs');
    const button = screen.getByRole('button', { name: 'Open navigation' });
    expect(button).toHaveAttribute('aria-expanded', 'false');
    await user.click(button);
    expect(button).toHaveAccessibleName('Close navigation');
    expect(button).toHaveAttribute('aria-expanded', 'true');
    await user.click(button);
    expect(button).toHaveAttribute('aria-expanded', 'false');
  });
});

describe('beside the icon rail', () => {
  beforeEach(() => setViewportWidth(VIEWPORT.desktop));

  function renderShell(collapsed: boolean) {
    window.history.replaceState(null, '', '/policy/grants');
    return renderWithProviders(
      <PreferencesProvider initialPreferences={mergeWithDefaults({ sidebar: { collapsed } })}>
        <SidebarStateProvider>
          <SidebarBrandHeader />
          <DashboardHeader />
        </SidebarStateProvider>
      </PreferencesProvider>,
      { scopes: ALL },
    );
  }

  it('starts with the button that unfolds the sidebar', () => {
    renderShell(true);
    const [unfold, ...others] = screen.getAllByRole('button', { name: 'Expand sidebar' });
    expect(others).toEqual([]);
    const follows = Node.DOCUMENT_POSITION_FOLLOWING;
    const logo = screen.getByRole('img', { name: 'Keelgate' });
    expect(logo.compareDocumentPosition(unfold!)).toBe(follows);
    expect(unfold!.compareDocumentPosition(screen.getByText('Policy'))).toBe(follows);
  });

  it('keeps the focus on the button as the keyboard folds and unfolds the sidebar', async () => {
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
