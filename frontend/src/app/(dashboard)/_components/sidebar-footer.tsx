'use client';

/**
 * @tier 3 — dashboard-shell-scoped. The sidebar's footer: the signed-in user as one row, or the
 * avatar alone in the icon rail.
 */

import { Stack } from '@keelgate/hades';
import { SidebarUserFooter } from './sidebar-user-footer';
import { useSidebarState } from './sidebar-state';

export function SidebarFooter({
  variant = 'fixed',
  version,
}: {
  variant?: 'fixed' | 'drawer';
  /** The release of this instance, for the account menu. */
  version?: string;
}) {
  const { mode } = useSidebarState();
  const rail = variant === 'fixed' && mode === 'rail';
  return (
    <Stack
      gap="none"
      align={rail ? 'center' : undefined}
      style={{ boxShadow: '0 -1px 0 0 var(--color-border-subtle)' }}
    >
      <SidebarUserFooter compact={rail} version={version} />
    </Stack>
  );
}
