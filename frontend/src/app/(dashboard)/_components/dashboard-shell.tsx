'use client';

/**
 * @tier 3 — dashboard-scoped. The dashboard chrome: sidebar, header, drawer and the providers they
 * read. The layout renders it with the viewer's saved preferences; stories render it with defaults.
 */

import type { ReactNode } from 'react';
import { PageLayout, Show } from '@keelgate/hades';
import { SIDEBAR_WIDTH } from '../_preferences/preferences.schema';
import { DashboardHeader } from './dashboard-header';
import { DashboardSidebar } from './dashboard-sidebar';
import { JumpToProvider } from './jump-to';
import { LiveWorkProvider } from './live-work';
import { MobileSidebarDrawer } from './mobile-sidebar-drawer';
import { PageGutter } from './page-gutter';
import { PlacePagesRow } from './place-pages';
import { RunPauseLine } from './run-pause-line';
import { SidebarBrandHeader } from './sidebar-brand-header';
import { SidebarFooter } from './sidebar-footer';
import { SidebarStateProvider, useSidebarState } from './sidebar-state';
import { WaitingProposalsProvider } from './waiting-proposals';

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
  const { collapsed, toggleCollapsed, width, setWidth } = useSidebarState();
  return (
    <PageLayout
      sidebarCollapsed={collapsed}
      sidebarWidth={width}
      sidebarWidthLimits={SIDEBAR_WIDTH}
      onSidebarWidthChange={setWidth}
      onSidebarFold={toggleCollapsed}
      sidebarHeader={<SidebarBrandHeader />}
      sidebar={<DashboardSidebar />}
      sidebarFooter={<SidebarFooter version={version} />}
      header={<DashboardHeader />}
      mobileDrawer={<MobileSidebarDrawer version={version} />}
    >
      <RunPauseLine />
      <Show below="md">
        <PlacePagesRow />
      </Show>
      <PageGutter>{children}</PageGutter>
      {after}
    </PageLayout>
  );
}

/**
 * Wrap the page in the dashboard chrome. Must sit inside `PreferencesProvider` and
 * `PermissionsProvider`. `live` reads what the agents are doing; a story passes `false` to show nothing
 * live without a network.
 */
export function DashboardShell({
  children,
  after,
  live = true,
  version,
}: {
  children: ReactNode;
  /** Rendered after the page, outside its gutter: the agent builder opens from here. */
  after?: ReactNode;
  live?: boolean;
  /** The release of this instance, for the account menu. */
  version?: string;
}) {
  const chrome = (
    <SidebarStateProvider>
      <JumpToProvider>
        <Chrome after={after} version={version}>
          {children}
        </Chrome>
      </JumpToProvider>
    </SidebarStateProvider>
  );
  if (!live) return chrome;
  return (
    <LiveWorkProvider>
      <WaitingProposalsProvider>{chrome}</WaitingProposalsProvider>
    </LiveWorkProvider>
  );
}
