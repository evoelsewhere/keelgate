'use client';

/**
 * @tier 3 — dashboard-shell-scoped. The sidebar's footer: the signed-in user as one row. In the
 * icon rail the fold button sits above the avatar.
 */

import { Stack } from '@keelgate/hades';
import { SidebarFoldButton } from './sidebar-fold-button';
import { SidebarUserFooter } from './sidebar-user-footer';
import { useSidebarState } from './sidebar-state';

export function SidebarFooter({ variant = 'fixed' }: { variant?: 'fixed' | 'drawer' }) {
  const { mode } = useSidebarState();
  const rail = variant === 'fixed' && mode === 'rail';
  return (
    <Stack gap="none" align={rail ? 'center' : undefined}>
      {rail && (
        <Stack paddingBlock="tight">
          <SidebarFoldButton />
        </Stack>
      )}
      <SidebarUserFooter compact={rail} />
    </Stack>
  );
}
