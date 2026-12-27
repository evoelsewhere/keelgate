'use client';

import { Navigation, Stack } from '@keelgate/hades';
import { NAV_GROUPS } from '../_utils';
import { AgentsAtWork, useOpenRunCount } from './agents-at-work';
import { JumpToButton } from './jump-to';
import { useSession } from './permissions-provider';
import { NavEmpty, NavSkeleton, NavUnread, PlaceGroup, type RowContext } from './sidebar-nav-rows';
import { useSidebarState } from './sidebar-state';
import { useNav } from './use-nav';

/**
 * The sidebar's navigation: the search, then the places of the console in groups with plain
 * headings, and the agents at work under Runs. It holds places only, so the whole menu fits a laptop
 * screen; the pages of a place are in the top bar (`PlacePages`).
 *
 * It draws one of two forms: full labels, or the icon rail with tooltips. The fixed sidebar follows
 * `useSidebarState().mode`; the drawer always draws full, and leaves the search to the top bar.
 * `onNavigate` is called when a link is followed: the drawer uses it to close itself.
 */
export function DashboardSidebar({
  onNavigate,
  variant = 'fixed',
}: {
  onNavigate?: () => void;
  variant?: 'fixed' | 'drawer';
}) {
  const { scopes, user, loaded, unread, retry } = useSession();
  const { mode } = useSidebarState();
  const { groups, active } = useNav();
  const openRuns = useOpenRunCount();
  const rail = variant === 'fixed' && mode === 'rail';

  const ctx: RowContext = {
    rail,
    active,
    onNavigate,
    under: { runs: <AgentsAtWork rail={rail} onNavigate={onNavigate} /> },
    ...(openRuns !== null && {
      counts: { runs: { count: openRuns, label: `${openRuns} runs open` } },
    }),
  };
  // Some places need no scope, but someone without any role finds nothing behind them. With no
  // user there is no session, which says nothing about their access.
  const empty = groups.length === 0 || (user !== null && scopes.length === 0);

  return (
    <Navigation aria-label="Main">
      <Stack padding="snug" gap="snug">
        {variant === 'fixed' && <JumpToButton form={rail ? 'icon' : 'field'} />}
        {!loaded ? (
          <NavSkeleton rail={rail} groups={NAV_GROUPS} />
        ) : unread ? (
          <NavUnread rail={rail} onRetry={retry} />
        ) : empty ? (
          <NavEmpty rail={rail} />
        ) : (
          groups.map((group) => <PlaceGroup key={group.id} group={group} ctx={ctx} />)
        )}
      </Stack>
    </Navigation>
  );
}
