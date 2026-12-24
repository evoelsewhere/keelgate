'use client';

/** @tier 3 — dashboard-shell-scoped. The navigation as this viewer sees it, and where they are in it. */
import { useMemo } from 'react';
import { usePathname, useSearchParams } from 'next/navigation';
import { NAV_GROUPS } from '../_utils/nav-entries';
import { findActive, resolveNav, type ActiveNav, type ResolvedGroup } from '../_utils/nav-layout';
import { useSession } from './permissions-provider';

export function useNav(): { groups: ResolvedGroup[]; active: ActiveNav | null } {
  const pathname = usePathname();
  const tab = useSearchParams()?.get('tab') ?? null;
  const { scopes } = useSession();
  const groups = useMemo(() => resolveNav(NAV_GROUPS, scopes), [scopes]);
  return { groups, active: findActive(groups, { pathname, tab }) };
}
