'use client';

/** @tier 3 — dashboard-scoped. Left-side slide-in drawer that renders the full sidebar nav below `lg`. */

import * as DialogPrimitive from '@radix-ui/react-dialog';
import { Button, Icon, Stack } from '@keelgate/hades';
import { DashboardSidebar } from './dashboard-sidebar';
import { SidebarBrandHeader } from './sidebar-brand-header';
import { SidebarFooter } from './sidebar-footer';
import { useSidebarState } from './sidebar-state';

// ── MobileSidebarDrawer ───────────────────────────────────────────────────────

/**
 * Full-height left-side drawer that renders the sidebar at full width: the same groups, items,
 * children and order as the fixed sidebar. It serves every viewport below `lg` (1024 px): the
 * hamburger in `DashboardHeader` opens it on a phone, and the rail's navigation button opens it on
 * a tablet.
 *
 * Built on Radix Dialog to get correct focus trapping, Escape-to-close,
 * scroll lock, and `aria-modal` for free. Passes `close` to `DashboardSidebar`
 * so nav link clicks automatically dismiss the drawer.
 */
export function MobileSidebarDrawer() {
  const { isOpen, close } = useSidebarState();

  return (
    <DialogPrimitive.Root open={isOpen} onOpenChange={(open) => !open && close()}>
      <DialogPrimitive.Portal>
        <DialogPrimitive.Overlay className="fixed inset-0 z-[39] bg-overlay-strong lg:hidden data-[state=open]:animate-in data-[state=closed]:animate-out data-[state=closed]:fade-out-0 data-[state=open]:fade-in-0 duration-200" />
        <DialogPrimitive.Content
          aria-describedby={undefined}
          className="fixed inset-y-0 left-0 z-40 flex h-dvh w-[20rem] max-w-[calc(100vw-3rem)] flex-col bg-surface pt-[env(safe-area-inset-top)] pb-[env(safe-area-inset-bottom)] shadow-[1px_0_0_0_var(--color-border-subtle),16px_0_32px_-16px_var(--color-overlay-strong)] lg:hidden data-[state=open]:animate-in data-[state=closed]:animate-out data-[state=closed]:slide-out-to-left-full data-[state=open]:slide-in-from-left-full duration-300 motion-reduce:duration-0"
        >
          {/* Visually hidden title for screen readers */}
          <DialogPrimitive.Title className="sr-only">Navigation</DialogPrimitive.Title>

          {/* Brand header — reuses the desktop SidebarBrandHeader (single source
              of the brand markup) and grafts on a close button. */}
          <Stack height="header" shrink>
            <SidebarBrandHeader
              variant="drawer"
              action={
                <DialogPrimitive.Close asChild>
                  <Button variant="ghost" size="icon" aria-label="Close navigation">
                    <Icon name="close" />
                  </Button>
                </DialogPrimitive.Close>
              }
            />
          </Stack>

          {/* Nav links — onNavigate closes the drawer */}
          <Stack grow overflowY="auto" style={{ scrollbarWidth: 'none' }}>
            <DashboardSidebar variant="drawer" onNavigate={close} />
          </Stack>

          <SidebarFooter variant="drawer" />
        </DialogPrimitive.Content>
      </DialogPrimitive.Portal>
    </DialogPrimitive.Root>
  );
}
