/**
 * Integration tests for what the header shows on its right: the live figures, the tenant, and how
 * the breadcrumb names a page. Which elements stay at which width is decided by CSS (`Show`), so
 * the tests check what is in the page and how it is named, not what a screen shows.
 */
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, within } from '@testing-library/react';
import { renderWithProviders } from '@keelgate/test-utils';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { NAV_GROUPS } from '../_utils';
import { DashboardHeader } from './dashboard-header';
import { StaticNavBadgesProvider, type NavBadges } from './nav-badges';
import { SidebarStateProvider } from './sidebar-state';

vi.mock('next/navigation', () => ({
  usePathname: vi.fn().mockReturnValue('/runs'),
}));

vi.mock('./permissions-provider', async (importOriginal) => ({
  ...(await importOriginal<typeof import('./permissions-provider')>()),
  useSession: vi.fn(),
}));

import { usePathname } from 'next/navigation';
import { useSession } from './permissions-provider';

function renderHeader(badges: NavBadges = {}) {
  return renderWithProviders(
    <SidebarStateProvider>
      <StaticNavBadgesProvider badges={badges}>
        <DashboardHeader />
      </StaticNavBadgesProvider>
    </SidebarStateProvider>,
  );
}

beforeEach(() => {
  vi.mocked(usePathname).mockReturnValue('/runs');
  vi.mocked(useSession).mockReturnValue({ scopes: [], user: null, loaded: true });
});

describe('DashboardHeader status', () => {
  it('shows nothing live when no run is running and none failed', () => {
    renderHeader();
    expect(screen.queryByRole('link', { name: /running|failed/ })).not.toBeInTheDocument();
  });

  it('links the live figures to the Runs page and names them for screen readers', () => {
    renderHeader({
      'runs-running': { count: 3, tone: 'pending', label: '3 runs running' },
      'runs-attention': { count: 2, tone: 'error', label: '2 runs failed in the last 24 hours' },
    });
    const link = screen.getByRole('link', {
      name: '2 runs failed in the last 24 hours, 3 runs running',
    });
    expect(link).toHaveAttribute('href', APP_ROUTES.runs);
    expect(link).toHaveTextContent('2');
    expect(link).toHaveTextContent('3');
  });
});

describe('DashboardHeader tenant', () => {
  it('names the tenant the session is in', () => {
    vi.mocked(useSession).mockReturnValue({
      scopes: [],
      user: null,
      loaded: true,
      tenantId: 't-1',
      tenants: [
        { id: 't-1', displayName: 'Acme Platform', active: true },
        { id: 't-2', displayName: 'Acme Sandbox', active: false },
      ] as never,
    });
    renderHeader();
    expect(screen.getByText('Acme Platform')).toBeInTheDocument();
    expect(screen.queryByText('Acme Sandbox')).not.toBeInTheDocument();
  });

  it('names the session tenant by its id when the eligible set leaves it out', () => {
    vi.mocked(useSession).mockReturnValue({
      scopes: [],
      user: null,
      loaded: true,
      tenantId: 'tenant-old',
      tenants: [{ id: 't-2', displayName: 'Acme Sandbox', active: false }] as never,
    });
    renderHeader();
    expect(screen.getByText('tenant-old')).toBeInTheDocument();
  });

  it('shows no tenant before the session says which', () => {
    renderHeader();
    expect(screen.queryByTitle(/./)).not.toBeInTheDocument();
  });
});

describe('DashboardHeader breadcrumb', () => {
  it('names a page that has a navigation entry by its label, not its path', () => {
    vi.mocked(usePathname).mockReturnValue(APP_ROUTES.policy.grants);
    renderHeader();
    expect(screen.getByText('Policy')).toBeInTheDocument();
    expect(screen.getByText('Grants')).toBeInTheDocument();
    expect(screen.queryByText('grants')).not.toBeInTheDocument();
  });

  it('names the policy overview Overview, not Policy twice', () => {
    vi.mocked(usePathname).mockReturnValue(APP_ROUTES.policy.overview);
    renderHeader();
    expect(screen.getAllByText('Policy')).toHaveLength(1);
    expect(screen.getByText('Overview')).toBeInTheDocument();
  });

  it('knows the section of every page the sidebar leads to', () => {
    const hrefs = NAV_GROUPS.flatMap((g) =>
      g.items.flatMap((i) => [i.href, ...(i.children ?? []).map((c) => c.href)]),
    );
    // An unknown section is called Dashboard, so only the Dashboard itself may be.
    for (const href of [...hrefs, APP_ROUTES.profile]) {
      if (href === APP_ROUTES.dashboard) continue;
      vi.mocked(usePathname).mockReturnValue(href.split('?')[0]!);
      const { unmount } = renderHeader();
      expect(screen.queryByText('Dashboard'), href).not.toBeInTheDocument();
      unmount();
    }
  });

  it('names a page with no entry by its path segment', () => {
    vi.mocked(usePathname).mockReturnValue('/agents/pr-summariser');
    renderHeader();
    expect(screen.getByText('pr-summariser')).toBeInTheDocument();
  });

  it('keeps the page name when the section crumb steps aside on a narrow screen', () => {
    vi.mocked(usePathname).mockReturnValue(APP_ROUTES.modelGateway.logs);
    renderHeader();
    const header = screen.getByText('Logs');
    expect(header).toBeInTheDocument();
    expect(
      within(header.closest('div')!.parentElement!).getByText('Model Gateway'),
    ).toBeInTheDocument();
  });
});
