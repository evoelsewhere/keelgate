'use client';

import { useMemo } from 'react';
import { usePathname, useSearchParams } from 'next/navigation';

import { Navigation, Stack } from '@keelgate/hades';
import { NAV_GROUPS } from '../_utils';
import { findActive, isBranchOpen, isGroupOpen, resolveLayout } from '../_utils/nav-layout';
import { usePreferences } from '../_preferences/preferences-context';
import { useNavBadges } from './nav-badges';
import { useSession } from './permissions-provider';
import {
  NavEmpty,
  NavSkeleton,
  RailGroup,
  SidebarGroup,
  type RowContext,
} from './sidebar-nav-rows';
import { useSidebarState } from './sidebar-state';

// ─── DashboardSidebar ─────────────────────────────────────────────────────────

/**
 * Primary navigation for the dashboard shell: groups with a label and a fold toggle, and items
 * that open into child pages. The order is the one \`NAV_GROUPS\` defines.
 *
 * It is dense on purpose, so the whole menu fits a laptop screen without a scrollbar: 32 px
 * items, 28 px children, and only the group that holds the current page open until the viewer opens
 * another. Which groups and branches they opened, and whether the sidebar is folded, are saved with
 * their preferences; what is saved tolerates entries added, removed or hidden by scope since.
 *
 * It draws one of two forms: full labels, or the icon rail (tooltips, and a flyout for items with
 * children). The fixed sidebar follows \`useSidebarState().mode\`; the drawer always draws full.
 *
 * Active state is derived from the pathname and \`tab\` query so it stays correct across
 * client-side navigations without any prop drilling. \`onNavigate\` is called when any nav link is
 * clicked: the drawer uses it to close itself.
 */
export function DashboardSidebar({
  onNavigate,
  variant = 'fixed',
}: {
  onNavigate?: () => void;
  variant?: 'fixed' | 'drawer';
}) {
  const pathname = usePathname();
  const tab = useSearchParams()?.get('tab') ?? null;
  const { scopes, user, loaded } = useSession();
  const { preferences, updatePreferences } = usePreferences();
  const { mode: fixedMode } = useSidebarState();
  const badges = useNavBadges();

  const rail = variant === 'fixed' && fixedMode === 'rail';
  const sidebar = preferences.sidebar;

  const groups = useMemo(() => resolveLayout(NAV_GROUPS, scopes), [scopes]);
  const active = findActive(groups, { pathname, tab });

  const ctx: RowContext = {
    active,
    badges,
    onNavigate,
    isGroupOpen: (id) => isGroupOpen(groups, id, active, sidebar),
    onGroupOpenChange: (id, open) =>
      updatePreferences((prev) => ({
        ...prev,
        sidebar: { ...prev.sidebar, groupOpen: { ...prev.sidebar.groupOpen, [id]: open } },
      })),
    isBranchOpen: (id) => isBranchOpen(id, active, sidebar),
    onBranchOpenChange: (id, open) =>
      updatePreferences((prev) => ({
        ...prev,
        sidebar: {
          ...prev.sidebar,
          openBranches: open
            ? [...new Set([...prev.sidebar.openBranches, id])]
            : prev.sidebar.openBranches.filter((b) => b !== id),
        },
      })),
  };

  let body: React.ReactNode;
  if (!loaded) {
    // Until the session names the viewer's scopes the rows are unknown. The open groups are known
    // from what is saved, so the placeholder already has the shape of the real list.
    const none = { groupId: null, itemId: null, childId: null };
    body = (
      <NavSkeleton
        rail={rail}
        groups={NAV_GROUPS.map((group) => ({
          id: group.id,
          rows: group.items.length,
          open: isGroupOpen(NAV_GROUPS, group.id, none, sidebar),
        }))}
      />
    );
  } else if (groups.length === 0 || (user !== null && scopes.length === 0)) {
    // Some entries need no scope, but someone without any role finds nothing behind them. With no
    // user the session could not be read, which says nothing about their access.
    body = <NavEmpty rail={rail} />;
  } else if (rail) {
    body = (
      <Stack gap="snug">
        {groups.map((group) => (
          <RailGroup key={group.id} group={group} ctx={ctx} />
        ))}
      </Stack>
    );
  } else {
    body = (
      <Stack gap="tight">
        {groups.map((group) => (
          <SidebarGroup key={group.id} group={group} ctx={ctx} />
        ))}
      </Stack>
    );
  }

  return (
    <Navigation aria-label="Main">
      <Stack paddingInline="snug" paddingBlock="snug">
        {body}
      </Stack>
    </Navigation>
  );
}
