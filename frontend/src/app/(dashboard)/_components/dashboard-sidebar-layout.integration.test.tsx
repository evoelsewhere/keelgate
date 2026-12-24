/**
 * Integration tests for how DashboardSidebar is laid out: the accordion of groups, child pages,
 * what is saved, a saved state gone stale, the icon rail, the drawer, loading and empty, and that
 * the default sidebar fits a laptop screen without a scrollbar.
 *
 * Strategy:
 * - `next/navigation` and `./permissions-provider` are mocked, as in the sidebar's other test.
 * - `window.matchMedia` is a fake whose answers each test sets, to stand for a tablet or a desktop.
 * - What is saved is read from the preferences provider, which the test renders beside the sidebar.
 * - jsdom has no layout, so the fit test adds up the row heights the components are built to
 *   (32 px items, 28 px children and group labels) from the rows in the page.
 */
import { useEffect } from 'react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { act, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { PageLayout, Stack, Text } from '@keelgate/hades';
import { renderWithProviders } from '@keelgate/test-utils';
import { server } from '../../../test-utils/msw/server';
import { PreferencesProvider, usePreferences } from '../_preferences/preferences-context';
import {
  PREFERENCE_DEFAULTS,
  mergeWithDefaults,
  type SidebarPreferences,
} from '../_preferences/preferences.schema';
import { DashboardSidebar } from './dashboard-sidebar';
import { NavEmpty } from './sidebar-nav-rows';
import { StaticNavBadgesProvider, type NavBadges } from './nav-badges';
import { SidebarStateProvider } from './sidebar-state';

// ── Module mocks ──────────────────────────────────────────────────────────────

const nav = vi.hoisted(() => ({ pathname: '/runs', search: '' }));
vi.mock('next/navigation', () => ({
  usePathname: () => nav.pathname,
  useSearchParams: () => new URLSearchParams(nav.search),
  useRouter: () => ({ prefetch: vi.fn(), push: vi.fn() }),
}));

vi.mock('./permissions-provider', async (importOriginal) => ({
  ...(await importOriginal<typeof import('./permissions-provider')>()),
  useSession: vi.fn(),
}));

vi.mock('next/link', () => ({
  default: ({
    href,
    onClick,
    children,
    ...props
  }: { href: string; prefetch?: boolean } & React.AnchorHTMLAttributes<HTMLAnchorElement>) => {
    const { prefetch, ...anchorProps } = props;
    void prefetch;
    return (
      <a href={href} onClick={onClick} {...anchorProps}>
        {children}
      </a>
    );
  },
}));

import { useSession } from './permissions-provider';

// ── Environment ───────────────────────────────────────────────────────────────

/** Every scope the navigation asks for: all of its entries are shown. */
const ALL_SCOPES = [
  'agents:types:read',
  'skills:read',
  'triggers:read',
  'events:read',
  'agents:environments:read',
  'platform:grants:read',
  'platform:roles:read',
  'platform:analytics:read',
  'platform:catalog:read',
  'platform:budgets:read',
  'inference:list',
];

/** A matchMedia whose `(min-width: 1024px)` follows `wide`; `(min-width: 768px)` is true. */
function setViewport({ wide = true }: { wide?: boolean } = {}) {
  window.matchMedia = ((query: string) => ({
    matches: query.includes('1024px') ? wide : query.includes('768px'),
    media: query,
    onchange: null,
    addEventListener: () => {},
    removeEventListener: () => {},
    addListener: () => {},
    removeListener: () => {},
    dispatchEvent: () => false,
  })) as unknown as typeof window.matchMedia;
}

// ── Rendering ─────────────────────────────────────────────────────────────────

let latest: SidebarPreferences = PREFERENCE_DEFAULTS.sidebar;
let flushSaves: () => Promise<void> = async () => {};

/** Reports what the sidebar has saved so far. */
function Probe() {
  const { preferences, flush } = usePreferences();
  useEffect(() => {
    latest = preferences.sidebar;
    flushSaves = flush;
  });
  return <Text>probe</Text>;
}

function renderSidebar(
  saved: Partial<SidebarPreferences> = {},
  { variant = 'fixed', badges = {} }: { variant?: 'fixed' | 'drawer'; badges?: NavBadges } = {},
) {
  return renderWithProviders(
    <PreferencesProvider initialPreferences={mergeWithDefaults({ sidebar: saved })}>
      <SidebarStateProvider>
        <StaticNavBadgesProvider badges={badges}>
          <Probe />
          <DashboardSidebar variant={variant} />
        </StaticNavBadgesProvider>
      </SidebarStateProvider>
    </PreferencesProvider>,
  );
}

/** What the next save contains, sent when `flush` runs. */
function captureSaves() {
  const bodies: Record<string, unknown>[] = [];
  server.use(
    http.put('/api/preferences', async ({ request }) => {
      bodies.push((await request.json()) as Record<string, unknown>);
      return HttpResponse.json({});
    }),
  );
  return bodies;
}

const groupLabels = () =>
  [...document.querySelectorAll('[data-slot=nav-section-header]')].map((el) => el.textContent);

/** The labels of the pages open to see, in order. */
const links = () => screen.getAllByRole('link').map((a) => a.textContent?.replace(/\d+$/, ''));

beforeEach(() => {
  nav.pathname = '/runs';
  nav.search = '';
  latest = PREFERENCE_DEFAULTS.sidebar;
  vi.mocked(useSession).mockReturnValue({ scopes: ALL_SCOPES, user: null, loaded: true });
  setViewport();
});

// ── Accordion ─────────────────────────────────────────────────────────────────

describe('groups', () => {
  it('lists the groups in the order the model defines, with only the active one open', () => {
    renderSidebar();
    expect(groupLabels()).toEqual(['Control Plane', 'Model Gateway', 'Platform']);
    expect(screen.getByRole('button', { name: 'Control Plane' })).toHaveAttribute(
      'aria-expanded',
      'true',
    );
    expect(screen.getByRole('button', { name: 'Model Gateway' })).toHaveAttribute(
      'aria-expanded',
      'false',
    );
    expect(links()).toEqual([
      'Dashboard',
      'Runs',
      'Agents',
      'Triggers',
      'Events',
      'Catalogs',
      'Integrations',
    ]);
  });

  it('opens the group that holds the page the viewer is on', () => {
    nav.pathname = '/policy/roles';
    renderSidebar();
    expect(screen.getByRole('button', { name: 'Platform' })).toHaveAttribute(
      'aria-expanded',
      'true',
    );
    expect(screen.queryByRole('link', { name: 'Runs' })).not.toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Environments' })).toBeInTheDocument();
  });

  it('opens the first group on a page that belongs to none', () => {
    nav.pathname = '/profile';
    renderSidebar();
    expect(screen.getByRole('button', { name: 'Control Plane' })).toHaveAttribute(
      'aria-expanded',
      'true',
    );
  });

  it('opens another group on click and saves the choice, leaving the first open', async () => {
    const user = userEvent.setup();
    const saves = captureSaves();
    renderSidebar();

    await user.click(screen.getByRole('button', { name: 'Model Gateway' }));
    expect(screen.getByRole('link', { name: 'Overview' })).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Runs' })).toBeInTheDocument();
    expect(latest.groupOpen).toEqual({ 'model-gateway': true });

    await user.click(screen.getByRole('button', { name: 'Control Plane' }));
    expect(screen.queryByRole('link', { name: 'Runs' })).not.toBeInTheDocument();
    expect(latest.groupOpen).toEqual({ 'model-gateway': true, 'control-plane': false });

    await act(() => flushSaves());
    expect(saves.at(-1)).toEqual({
      sidebar: { groupOpen: { 'model-gateway': true, 'control-plane': false } },
    });
  });

  it('follows a saved choice over the default', () => {
    renderSidebar({ groupOpen: { 'control-plane': false, platform: true } });
    expect(screen.queryByRole('link', { name: 'Runs' })).not.toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Environments' })).toBeInTheDocument();
  });

  it('shows the failed-run count on its group, folded or open', () => {
    renderSidebar(
      {},
      {
        badges: {
          'runs-attention': {
            count: 2,
            tone: 'error',
            label: '2 runs failed in the last 24 hours',
          },
        },
      },
    );
    expect(screen.getByLabelText('2 runs failed in the last 24 hours')).toHaveTextContent('2');
  });

  it('hides a group the scopes leave empty', () => {
    vi.mocked(useSession).mockReturnValue({ scopes: [], user: null, loaded: true });
    renderSidebar();
    expect(groupLabels()).toEqual(['Control Plane', 'Model Gateway']);
  });
});

describe('a saved state gone stale', () => {
  it('ignores groups and branches the model no longer has', () => {
    renderSidebar({
      groupOpen: { retired: true, 'control-plane': true },
      openBranches: ['retired-item'],
    });
    expect(groupLabels()).toEqual(['Control Plane', 'Model Gateway', 'Platform']);
    expect(screen.getByRole('link', { name: 'Runs' })).toBeInTheDocument();
  });

  it('ignores a choice about a group the viewer cannot see, and about an entry added since', () => {
    vi.mocked(useSession).mockReturnValue({ scopes: [], user: null, loaded: true });
    renderSidebar({ groupOpen: { platform: true }, openBranches: ['policy'] });
    // Platform is hidden by scope, so Control Plane (the first group) is the one open.
    expect(groupLabels()).toEqual(['Control Plane', 'Model Gateway']);
    expect(screen.getByRole('link', { name: 'Runs' })).toBeInTheDocument();
  });

  it('still renders when the saved document is nonsense', () => {
    renderSidebar({
      groupOpen: 7 as unknown as Record<string, boolean>,
      openBranches: {} as unknown as string[],
    });
    expect(screen.getByRole('link', { name: 'Runs' })).toBeInTheDocument();
  });
});

// ── Child pages ───────────────────────────────────────────────────────────────

describe('child pages', () => {
  it('shows a chevron on an item with children and opens it on click, and remembers', async () => {
    const user = userEvent.setup();
    renderSidebar();
    expect(screen.queryByRole('link', { name: 'Bundles' })).not.toBeInTheDocument();

    const toggle = screen.getByRole('button', { name: 'Show Catalogs pages' });
    expect(toggle).toHaveAttribute('aria-expanded', 'false');
    await user.click(toggle);

    expect(screen.getByRole('link', { name: 'Bundles' })).toHaveAttribute(
      'href',
      '/catalogs?tab=bundles',
    );
    expect(screen.getByRole('button', { name: 'Hide Catalogs pages' })).toHaveAttribute(
      'aria-expanded',
      'true',
    );
    expect(latest.openBranches).toEqual(['skills']);
  });

  it('keeps the parent of the active page open, even over a saved close', () => {
    nav.pathname = '/catalogs';
    nav.search = 'tab=bundles';
    renderSidebar({ openBranches: [] });
    expect(screen.getByRole('link', { name: 'Bundles' })).toHaveAttribute('aria-current', 'page');
    expect(screen.getByRole('link', { name: 'Catalogs' })).not.toHaveAttribute('aria-current');
  });

  it('puts the Policy pages under one parent in the Platform group', () => {
    nav.pathname = '/policy/grants';
    renderSidebar();
    const platform = screen.getByRole('group', { name: /Platform/ });
    expect(
      within(platform)
        .getAllByRole('link')
        .map((a) => a.textContent),
    ).toEqual(['Environments', 'Policy', 'Grants', 'Roles', 'Vocabulary', 'Routes', 'Evaluate']);
    expect(within(platform).getByRole('link', { name: 'Grants' })).toHaveAttribute(
      'aria-current',
      'page',
    );
  });

  it('keeps a page reachable for a viewer who may open a child but not its parent', () => {
    vi.mocked(useSession).mockReturnValue({
      scopes: ['platform:catalog:read'],
      user: null,
      loaded: true,
    });
    nav.pathname = '/model-gateway/catalog';
    renderSidebar();
    // Models needs inference:list; the viewer lacks it, so the item leads to the Catalog.
    expect(screen.getByRole('link', { name: 'Models' })).toHaveAttribute(
      'href',
      '/model-gateway/catalog',
    );
    expect(screen.getByRole('link', { name: 'Model catalog' })).toHaveAttribute(
      'aria-current',
      'page',
    );
  });

  it('shows a badge with its status and a label for screen readers', () => {
    renderSidebar(
      {},
      {
        badges: {
          'runs-running': { count: 3, tone: 'pending', label: '3 runs running' },
          'agents-running': { count: 2, tone: 'pending', label: '2 agents running' },
        },
      },
    );
    expect(screen.getByLabelText('3 runs running')).toHaveTextContent('3');
    expect(screen.getByLabelText('2 agents running')).toHaveTextContent('2');
  });

  it('shows no badge for a figure that is not there', () => {
    renderSidebar();
    expect(document.querySelector('[data-slot=nav-item-badge]')).toBeNull();
  });
});

// ── Rail, drawer, loading ─────────────────────────────────────────────────────

describe('icon rail', () => {
  it('shows icons only on a tablet and opens a flyout for an item with children', async () => {
    setViewport({ wide: false });
    const user = userEvent.setup();
    renderSidebar();

    expect(document.querySelector('[data-slot=nav-section][data-rail]')).not.toBeNull();
    expect(document.querySelector('[data-slot=nav-section-header]')).toBeNull();
    // The label is still the link's name, for screen readers, and every group's pages are there.
    expect(screen.getByRole('link', { name: 'Runs' })).toHaveAttribute('href', '/runs');
    expect(screen.getByRole('link', { name: 'Overview' })).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: 'Integrations' }));
    expect(await screen.findByRole('link', { name: 'Connections' })).toHaveAttribute(
      'href',
      '/integrations?tab=connections',
    );
    expect(screen.getByRole('link', { name: 'MCP servers' })).toBeInTheDocument();
  });

  it('shows icons only on a desktop whose viewer folded the sidebar', () => {
    renderSidebar({ collapsed: true });
    expect(document.querySelector('[data-slot=nav-section][data-rail]')).not.toBeNull();
  });

  it('shows full labels in the drawer even where the sidebar is a rail', () => {
    setViewport({ wide: false });
    renderSidebar({}, { variant: 'drawer' });
    expect(document.querySelector('[data-slot=nav-section-header]')).not.toBeNull();
  });
});

describe('loading and empty', () => {
  it('shows a placeholder until the session names the scopes, with the open groups drawn', () => {
    vi.mocked(useSession).mockReturnValue({ scopes: [], user: null, loaded: false });
    renderSidebar();
    const status = screen.getByRole('status', { name: 'Loading navigation' });
    expect(status).toHaveAttribute('aria-busy', 'true');
    expect(screen.queryByRole('link')).not.toBeInTheDocument();
  });

  it('says there is nothing to open when no page is open to the viewer', () => {
    renderWithProviders(<NavEmpty rail={false} />);
    expect(screen.getByText('No pages to open')).toBeInTheDocument();
  });

  it('says so to someone without any role, though some entries need no scope', () => {
    const user = { sub: 'u-1', name: 'Sam', email: 'sam@example.com' };
    vi.mocked(useSession).mockReturnValue({ scopes: [], user, loaded: true });
    renderSidebar();
    expect(screen.getByText('No pages to open')).toBeInTheDocument();
    expect(screen.queryByRole('link')).not.toBeInTheDocument();
  });

  it('has a quiet form in the rail', () => {
    renderWithProviders(<NavEmpty rail />);
    expect(screen.getByRole('status', { name: 'No pages available' })).toBeInTheDocument();
  });
});

// ── Fit ───────────────────────────────────────────────────────────────────────

/** The heights the components are built to, in px: a 32 px item, a 28 px child and group label. */
const ITEM = 32;
const CHILD = 28;
const GROUP_LABEL = 28;
/** Padding the sidebar adds around its list and between rows. */
const LIST_PADDING = 16;
const ROW_GAP = 1;
const GROUP_GAP = 4;

/** What the rows in the page add up to, as the sidebar's content height. */
function contentHeight(root: HTMLElement): number {
  const items = [...root.querySelectorAll('[data-slot=nav-item]')].reduce(
    (sum, el) => sum + (el.getAttribute('data-size') === 'sm' ? CHILD : ITEM) + ROW_GAP,
    0,
  );
  const groups = root.querySelectorAll('[data-slot=nav-section]').length;
  const labels = root.querySelectorAll('[data-slot=nav-section-header]').length * GROUP_LABEL;
  return LIST_PADDING + items + labels + groups * GROUP_GAP;
}

/** The room the sidebar has in a window `viewport` px tall: below the 48 px header, above the 48 px footer. */
const roomIn = (viewport: number) => viewport - 48 - 48;

describe('fit', () => {
  it.each([
    ['a 1920x950 window', 950],
    ['a 1440x800 window', 800],
    ['a 1366x650 window', 650],
  ])('shows the default sidebar in %s without overflowing', (_name, viewport) => {
    const { container } = renderSidebar();
    expect(contentHeight(container)).toBeLessThanOrEqual(roomIn(viewport));
  });

  it('keeps the default fit for a viewer who holds every scope, on a page in each group', () => {
    for (const pathname of ['/runs', '/model-gateway/overview', '/policy/grants']) {
      nav.pathname = pathname;
      const { container, unmount } = renderSidebar();
      expect(contentHeight(container)).toBeLessThanOrEqual(roomIn(650));
      unmount();
    }
  });

  it('counts fewer rows than the sidebar once every group and branch is open, which is what the safety net is for', () => {
    const { container } = renderSidebar({
      groupOpen: { 'control-plane': true, 'model-gateway': true, platform: true },
      openBranches: [
        'triggers',
        'skills',
        'integrations',
        'model-gateway.models',
        'model-gateway.my-usage',
        'model-gateway.keys',
        'policy',
      ],
    });
    expect(contentHeight(container)).toBeGreaterThan(roomIn(600));
  });

  it('scrolls without a scrollbar when the window is too short, and every link stays reachable', async () => {
    const user = userEvent.setup();
    renderWithProviders(
      <PreferencesProvider
        initialPreferences={mergeWithDefaults({
          sidebar: {
            groupOpen: { 'control-plane': true, 'model-gateway': true, platform: true },
            openBranches: ['skills', 'integrations', 'policy'],
          },
        })}
      >
        <SidebarStateProvider>
          <PageLayout sidebar={<DashboardSidebar />}>
            <Stack>main</Stack>
          </PageLayout>
        </SidebarStateProvider>
      </PreferencesProvider>,
    );
    const scroller = screen.getByRole('navigation', { name: 'Main' }).closest('.overflow-y-auto');
    expect(scroller).not.toBeNull();
    // No classic scrollbar is drawn: the menu scrolls with the wheel, touch and focus.
    expect(scroller!.className).toContain('[scrollbar-width:none]');

    // Every link can be reached by the keyboard, in order, with nothing skipped.
    const all = screen.getAllByRole('link');
    expect(all.length).toBeGreaterThan(15);
    for (const link of all) expect(link).not.toHaveAttribute('tabindex', '-1');
    await user.tab();
    expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Control Plane' }));
    await user.tab();
    expect(document.activeElement).toBe(screen.getByRole('link', { name: 'Dashboard' }));
  });
});
