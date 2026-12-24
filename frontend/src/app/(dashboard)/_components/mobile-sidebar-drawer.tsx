'use client';

/** @tier 3 — dashboard-scoped. Left-side slide-in drawer that renders the full sidebar nav below `lg`. */

import { Button, Icon, SidePanel, SidePanelAccessibleTitle, Stack } from '@keelgate/hades';
import { DashboardSidebar } from './dashboard-sidebar';
import { SidebarBrandHeader } from './sidebar-brand-header';
import { SidebarFooter } from './sidebar-footer';
import { useSidebarState } from './sidebar-state';

/**
 * The sidebar at full width in a panel from the left, for every viewport below `lg` (1024 px): the
 * hamburger in `DashboardHeader` opens it on a phone, and the rail's button opens it on a tablet.
 * Following a link closes it.
 */
export function MobileSidebarDrawer({ version }: { version?: string }) {
  const { isOpen, close } = useSidebarState();

  return (
    <SidePanel open={isOpen} onClose={close} side="left" width="min(20rem, calc(100vw - 3rem))">
      <SidePanelAccessibleTitle>Navigation</SidePanelAccessibleTitle>
      <Stack
        height="full"
        gap="none"
        style={{
          paddingTop: 'env(safe-area-inset-top)',
          paddingBottom: 'env(safe-area-inset-bottom)',
        }}
      >
        <Stack height="header" shrink>
          <SidebarBrandHeader
            variant="drawer"
            action={
              <Button variant="ghost" size="icon" aria-label="Close navigation" onClick={close}>
                <Icon name="close" />
              </Button>
            }
          />
        </Stack>
        <Stack grow overflowY="auto" style={{ minHeight: 0, scrollbarWidth: 'none' }}>
          <DashboardSidebar variant="drawer" onNavigate={close} />
        </Stack>
        <SidebarFooter variant="drawer" version={version} />
      </Stack>
    </SidePanel>
  );
}
