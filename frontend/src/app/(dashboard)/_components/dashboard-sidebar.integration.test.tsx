/**
 * Integration tests for the sidebar: which places a viewer sees, which one is marked, the agents at
 * work under Runs, and its forms: the icon rail, the drawer, loading and empty.
 *
 * `next/navigation` and the session are mocked, so each test sets the address and the scopes. What is
 * where in the navigation is tested in `_utils/nav-layout.test.ts`.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { renderWithProviders } from '@keelgate/test-utils';
import { VIEWPORT, setViewportWidth } from '@keelgate/test-utils/viewport';
import { PreferencesProvider } from '../_preferences/preferences-context';
import { mergeWithDefaults } from '../_preferences/preferences.schema';
import { DashboardSidebar } from './dashboard-sidebar';
import { StaticLiveWorkProvider, type LiveWork } from './live-work';
import { openRun } from './shell-test-support';
import { SidebarStateProvider } from './sidebar-state';

const nav = vi.hoisted(() => ({ pathname: '/runs', search: '', prefetch: vi.fn() }));
vi.mock('next/navigation', () => ({
  usePathname: () => nav.pathname,
  useSearchParams: () => new URLSearchParams(nav.search),
  useRouter: () => ({ prefetch: nav.prefetch, push: vi.fn() }),
}));

vi.mock('./permissions-provider', async (importOriginal) => ({
  ...(await importOriginal<typeof import('./permissions-provider')>()),
  useSession: vi.fn(),
}));

import { useSession } from './permissions-provider';

const ALL = [
  'agents:read',
  'skills:read',
  'triggers:read',
  'events:read',
  'platform:read',
  'inference:list',
];

const as = (scopes: string[], over = {}) =>
  vi.mocked(useSession).mockReturnValue({ scopes, user: null, loaded: true, ...over });

beforeEach(() => {
  nav.pathname = '/runs';
  nav.search = '';
  nav.prefetch.mockClear();
  setViewportWidth(VIEWPORT.desktop);
  as(ALL);
});
afterEach(() => vi.restoreAllMocks());

function renderSidebar({
  collapsed = false,
  variant = 'fixed',
  work = {},
}: { collapsed?: boolean; variant?: 'fixed' | 'drawer'; work?: Partial<LiveWork> } = {}) {
  return renderWithProviders(
    <PreferencesProvider initialPreferences={mergeWithDefaults({ sidebar: { collapsed } })}>
      <SidebarStateProvider>
        <StaticLiveWorkProvider work={work}>
          <DashboardSidebar variant={variant} />
        </StaticLiveWorkProvider>
      </SidebarStateProvider>
    </PreferencesProvider>,
  );
}

const placesOf = (group: string) =>
  within(screen.getByRole('group', { name: group }))
    .getAllByRole('link')
    .map((link) => link.textContent);

describe('places', () => {
  it('lists them in groups, with nothing to unfold', () => {
    renderSidebar();
    expect(placesOf('Start')).toEqual(['Dashboard', 'Runs']);
    expect(placesOf('Build')).toEqual([
      'Factories',
      'Environments',
      'Skills & plugins',
      'Integrations',
    ]);
    expect(placesOf('Gateway')).toEqual(['Models', 'Usage', 'API keys']);
    expect(placesOf('Govern')).toEqual(['Events', 'Policy', 'Settings']);
    expect(document.querySelector('[aria-expanded]')).toBeNull();
  });

  it('leaves out what the scopes do not admit, and leads to the page that is open', () => {
    as(['platform:roles:read', 'agents:types:pr-summariser:read']);
    renderSidebar();
    expect(placesOf('Build')).toEqual(['Factories', 'Integrations']);
    expect(screen.getByRole('link', { name: 'Factories' })).toHaveAttribute('href', '/agents');
    expect(screen.getByRole('link', { name: 'Policy' })).toHaveAttribute('href', '/policy/roles');
    expect(screen.getByRole('link', { name: 'Integrations' })).toHaveAttribute(
      'href',
      '/integrations?tab=mcp-servers',
    );
  });

  it('marks the place the viewer is on, and as the page only where it is', () => {
    nav.pathname = '/policy/overview';
    const { unmount } = renderSidebar();
    expect(screen.getByRole('link', { name: 'Policy' })).toHaveAttribute('aria-current', 'page');
    expect(document.querySelectorAll('[aria-current]')).toHaveLength(1);
    unmount();

    nav.pathname = '/policy/grants';
    renderSidebar();
    expect(screen.getByRole('link', { name: 'Policy' })).toHaveAttribute('aria-current', 'true');
  });

  it('fetches a page ahead when a mouse or the focus reaches its link, never on touch', () => {
    renderSidebar();
    const link = screen.getByRole('link', { name: 'Runs' });
    fireEvent.pointerEnter(link, { pointerType: 'touch' });
    expect(nav.prefetch).not.toHaveBeenCalled();
    fireEvent.pointerEnter(link, { pointerType: 'mouse' });
    fireEvent.focus(link);
    expect(nav.prefetch.mock.calls).toEqual([['/runs'], ['/runs']]);
  });
});

describe('agents at work', () => {
  const work = (runs: LiveWork['runs'], counts: LiveWork['counts'] = null) => ({ runs, counts });

  it('lists the run that waits first, says so, and leads to each run', () => {
    renderSidebar({ work: work([openRun('r-1', 'active'), openRun('r-2', 'idle')]) });
    const rows = within(screen.getByRole('group', { name: 'Agents at work' })).getAllByRole('link');
    expect(rows.map((row) => row.textContent)).toEqual([
      'Task r-2Waits for you4m',
      'Task r-1Builder11m',
    ]);
    expect(rows[1]).toHaveAttribute('href', '/agents/builder/runs/r-1');
  });

  it('keeps a row for a run at work while others wait, and counts them all on Runs', () => {
    renderSidebar({
      work: work(
        [
          openRun('w-1', 'idle'),
          openRun('w-2', 'idle'),
          openRun('w-3', 'idle'),
          openRun('a-1', 'active'),
        ],
        { running: 1, waiting: 6, failed: 0 },
      ),
    });
    const rows = within(screen.getByRole('group', { name: 'Agents at work' })).getAllByRole('link');
    expect(rows.map((row) => row.getAttribute('title'))).toEqual([
      'Task w-1, Builder',
      'Task a-1, Builder',
    ]);
    expect(screen.getByLabelText('7 runs open')).toHaveTextContent('7');
  });

  it('says when none works, and nothing while that is not known', () => {
    const { unmount } = renderSidebar({ work: work([]) });
    expect(screen.getByText('No agent is working')).toBeVisible();
    unmount();
    renderSidebar();
    expect(screen.queryByText('No agent is working')).toBeNull();
    expect(screen.queryByRole('group', { name: 'Agents at work' })).toBeNull();
  });
});

describe('forms', () => {
  it.each([
    ['a tablet', VIEWPORT.tablet, false],
    ['a desktop where the viewer folded it', VIEWPORT.desktop, true],
  ])('is icons with names on %s', (_name, width, collapsed) => {
    setViewportWidth(width);
    renderSidebar({ collapsed, work: { runs: [openRun('r-1', 'idle')] } });
    expect(screen.queryByText('Build')).toBeNull();
    expect(screen.getByRole('link', { name: 'Skills & plugins' })).toHaveAttribute(
      'href',
      '/catalogs',
    );
    expect(screen.getByRole('link', { name: /Task r-1, Builder/ })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Jump to' })).toBeInTheDocument();
  });

  it('is full in the drawer of a tablet, without the search of the top bar', () => {
    setViewportWidth(VIEWPORT.tablet);
    renderSidebar({ variant: 'drawer' });
    expect(screen.getByText('Build')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /Jump to/ })).toBeNull();
  });

  it('is a placeholder until the session names the scopes', () => {
    as([], { loaded: false });
    renderSidebar();
    expect(screen.getByRole('status', { name: 'Loading navigation' })).toHaveAttribute(
      'aria-busy',
      'true',
    );
    expect(screen.queryByRole('link')).toBeNull();
  });

  it('does not say that there is no access when the permissions could not be read', async () => {
    const retry = vi.fn();
    as([], { user: { sub: 'u-1', name: 'Sam', email: 'sam@example.com' }, unread: true, retry });
    renderSidebar();
    expect(screen.getByRole('status')).toHaveTextContent('Your permissions did not load');
    expect(screen.queryByText('No pages to open')).toBeNull();
    await userEvent.click(screen.getByRole('button', { name: 'Try again' }));
    expect(retry).toHaveBeenCalled();
  });

  it('says so to someone without any role, though some places need no scope', () => {
    as([], { user: { sub: 'u-1', name: 'Sam', email: 'sam@example.com' } });
    renderSidebar();
    expect(screen.getByText('No pages to open')).toBeInTheDocument();
    expect(screen.queryByRole('link')).toBeNull();
  });
});
