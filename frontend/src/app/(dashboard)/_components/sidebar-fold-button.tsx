'use client';

/** @tier 3 — dashboard-shell-scoped. Beside the logo: the button that folds the sidebar to its icon rail and back. */

import type { MouseEvent } from 'react';
import { Button, Icon, Tooltip, TooltipContent, TooltipTrigger } from '@keelgate/hades';
import { useSidebarState } from './sidebar-state';

const FOLD_BUTTON_ID = 'sidebar-fold';

/**
 * Folds the sidebar to its icon rail, or unfolds it. Where the sidebar cannot unfold (a tablet,
 * where it is always the rail) the button opens the drawer instead and says so.
 *
 * The full sidebar and the top bar each draw it, one at a time, so pressing it replaces it. A person
 * who pressed it with the keyboard keeps the focus on the one that took its place.
 */
export function SidebarFoldButton() {
  const { mode, collapsed, toggleCollapsed, hasFixedSidebar } = useSidebarState();
  const label =
    !hasFixedSidebar || (mode === 'rail' && !collapsed)
      ? 'Open navigation'
      : collapsed
        ? 'Expand sidebar'
        : 'Collapse sidebar';
  const press = (event: MouseEvent) => {
    toggleCollapsed();
    // A click made by a key carries no pointer count.
    if (event.detail === 0 && label !== 'Open navigation')
      requestAnimationFrame(() => document.getElementById(FOLD_BUTTON_ID)?.focus());
  };
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <Button
          id={FOLD_BUTTON_ID}
          variant="muted"
          size="toolbar"
          shape="soft"
          aria-label={label}
          onClick={press}
        >
          <Icon name="panel-left" size="md" />
        </Button>
      </TooltipTrigger>
      <TooltipContent side="right">{label}</TooltipContent>
    </Tooltip>
  );
}
