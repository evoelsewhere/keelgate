'use client';

/** @tier 3 — dashboard-shell-scoped. The button that folds the sidebar to its icon rail and back. */

import { Button, Icon, Tooltip, TooltipContent, TooltipTrigger } from '@keelgate/hades';
import { useSidebarState } from './sidebar-state';

/**
 * Folds the sidebar to its icon rail, or unfolds it. Where the sidebar cannot unfold (a tablet,
 * where it is always the rail) the button opens the drawer instead and says so.
 */
export function SidebarFoldButton() {
  const { mode, collapsed, toggleCollapsed, hasFixedSidebar } = useSidebarState();
  const label =
    !hasFixedSidebar || (mode === 'rail' && !collapsed)
      ? 'Open navigation'
      : collapsed
        ? 'Expand sidebar'
        : 'Collapse sidebar';
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <Button variant="muted" size="icon-sm" aria-label={label} onClick={toggleCollapsed}>
          <Icon name="panel-left" size="2xs" />
        </Button>
      </TooltipTrigger>
      <TooltipContent side="right">{label}</TooltipContent>
    </Tooltip>
  );
}
