'use client';

/**
 * @tier 3 — dashboard-scoped. The dashboard chrome: sidebar, header, drawer and the providers they
 * read. The layout renders it with the viewer's saved preferences; stories render it with defaults.
 */

import type { ReactNode } from 'react';
import { PageLayout } from '@keelgate/hades';
import { DashboardHeader } from './dashboard-header';
import { DashboardSidebar } from './dashboard-sidebar';
import { MobileSidebarDrawer } from './mobile-sidebar-drawer';
import { NavBadgesProvider } from './nav-badges';
import { PageGutter } from './page-gutter';
import { SidebarBrandHeader } from './sidebar-brand-header';
import { SidebarFooter } from './sidebar-footer';
import { SidebarStateProvider, useSidebarState } from './sidebar-state';

function Chrome({
  children,
  after,
  version,
}: {
  children: ReactNode;
  after?: ReactNode;
  version?: string;
}) {
  // From the saved preference, so the server render and the first client render agree on the
  // sidebar's width. Below `lg` the layout makes it a rail whatever this says.
  const { collapsed } = useSidebarState();
  return (
    <PageLayout
      sidebarCollapsed={collapsed}
      sidebarHeader={<SidebarBrandHeader />}
      sidebar={<DashboardSidebar />}
      sidebarFooter={<SidebarFooter />}
      header={<DashboardHeader version={version} />}
      mobileDrawer={<MobileSidebarDrawer />}
    >
      <PageGutter>{children}</PageGutter>
      {after}
    </PageLayout>
  );
}

/**
 * Wrap the page in the dashboard chrome. Must sit inside `PreferencesProvider` and
 * `PermissionsProvider`. `badges` leaves the live figures to the run stats endpoint; a story passes
 * `false` to show none without a network.
 */
export function DashboardShell({
  children,
  after,
  badges = true,
  version,
}: {
  children: ReactNode;
  /** Rendered after the page, outside its gutter: the agent builder opens from here. */
  after?: ReactNode;
  badges?: boolean;
  /** The release of this instance, for the top bar. */
  version?: string;
}) {
  const chrome = (
    <SidebarStateProvider>
      <Chrome after={after} version={version}>
        {children}
      </Chrome>
    </SidebarStateProvider>
  );
  return badges ? <NavBadgesProvider>{chrome}</NavBadgesProvider> : chrome;
}
