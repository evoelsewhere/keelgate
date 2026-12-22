import { hasScopeCovering, hasScopeWithin } from '@keelgate/lib/permissions';
import type { SidebarPreferences } from '../_preferences/preferences.schema';
import type { NavChild, NavEntry, NavGroup } from './nav-entries';

/**
 * The sidebar's layout: the navigation model (`NAV_GROUPS`, in the order it defines) filtered by
 * the viewer's scopes, and the rules that say which groups and branches are open. Pure, so the same
 * functions serve the server render, the client and the tests.
 */

// ─── Types ────────────────────────────────────────────────────────────────────

export interface ResolvedItem extends Omit<NavEntry, 'children'> {
  /** The children the viewer may see. */
  children: NavChild[];
}

export interface ResolvedGroup extends Omit<NavGroup, 'items'> {
  /** The items the viewer may see. */
  items: ResolvedItem[];
}

/** Where the viewer is: the path, and the `tab` query when the page has tabs. */
export interface NavHere {
  pathname: string;
  tab: string | null;
}

export interface ActiveNav {
  groupId: string | null;
  itemId: string | null;
  childId: string | null;
}

// ─── Scopes ───────────────────────────────────────────────────────────────────

/** Whether the viewer's scopes admit the entry. An entry with no `requiredScope` is open to all. */
export function isEntryVisible(
  entry: { requiredScope?: string; allowNarrowerScope?: boolean },
  scopes: readonly string[],
): boolean {
  if (!entry.requiredScope) return true;
  const holds = entry.allowNarrowerScope ? hasScopeWithin : hasScopeCovering;
  return holds([...scopes], entry.requiredScope);
}

// ─── Resolve ──────────────────────────────────────────────────────────────────

/**
 * The layout for one viewer: entries the scopes hide are left out, children are filtered on their
 * own scope, and a group with nothing left goes. An item whose own page the viewer may not open
 * stays while one of its children is open to them, and leads to the first of those, so a page is
 * never lost to a viewer who may open it because it moved under a parent.
 */
export function resolveLayout(
  model: readonly NavGroup[],
  scopes: readonly string[],
): ResolvedGroup[] {
  return model.flatMap((group): ResolvedGroup[] => {
    const items = group.items.flatMap((entry): ResolvedItem[] => {
      const { children: modelChildren = [], ...rest } = entry;
      const children = modelChildren.filter((child) => isEntryVisible(child, scopes));
      if (isEntryVisible(entry, scopes)) return [{ ...rest, children }];
      const [first] = children;
      return first ? [{ ...rest, href: first.href, children }] : [];
    });
    if (items.length === 0) return [];
    const { items: _items, ...rest } = group;
    void _items;
    return [{ ...rest, items }];
  });
}

// ─── Active route ─────────────────────────────────────────────────────────────

function splitHref(href: string): { path: string; tab: string | null } {
  const [path = '', query = ''] = href.split('?');
  return { path, tab: new URLSearchParams(query).get('tab') };
}

function underPath(pathname: string, prefix: string): boolean {
  const base = prefix.endsWith('/') ? prefix.slice(0, -1) : prefix;
  return pathname === base || pathname.startsWith(`${base}/`);
}

/**
 * Whether the page belongs to the entry: its own path or any page beneath it, or one of the
 * entry's `alsoActiveOn` prefixes. An entry that is one tab of a page also needs that tab open,
 * unless the page is one of its `alsoActiveOn` prefixes.
 */
export function entryMatches(
  entry: Pick<NavChild, 'href' | 'alsoActiveOn'>,
  here: NavHere,
): boolean {
  const { path, tab } = splitHref(entry.href);
  if (entry.alsoActiveOn?.some((prefix) => underPath(here.pathname, prefix))) return true;
  if (tab !== null) return here.pathname === path && here.tab === tab;
  return underPath(here.pathname, path);
}

/**
 * The group, item and child the viewer is on. A child that matches wins over its parent, so a tab
 * lights the tab and not the page it sits on; the parent is still reported so it can stay open.
 */
export function findActive(groups: readonly ResolvedGroup[], here: NavHere): ActiveNav {
  for (const group of groups) {
    for (const item of group.items) {
      const child = item.children.find((c) => entryMatches(c, here));
      if (child) return { groupId: group.id, itemId: item.id, childId: child.id };
    }
  }
  for (const group of groups) {
    const item = group.items.find((i) => entryMatches(i, here));
    if (item) return { groupId: group.id, itemId: item.id, childId: null };
  }
  return { groupId: null, itemId: null, childId: null };
}

// ─── Open state ───────────────────────────────────────────────────────────────

/**
 * Whether a group shows its items. What the person chose wins; with no choice a group is open when
 * it holds the page they are on, and, on a page no group holds, when it is the first group, so the
 * sidebar is never a column of closed labels.
 */
export function isGroupOpen(
  groups: readonly Pick<ResolvedGroup, 'id'>[],
  groupId: string,
  active: ActiveNav,
  sidebar: Pick<SidebarPreferences, 'groupOpen'>,
): boolean {
  const chosen = sidebar.groupOpen[groupId];
  if (chosen !== undefined) return chosen;
  return active.groupId === null ? groups[0]?.id === groupId : active.groupId === groupId;
}

/** Whether an item shows its children: the person opened it, or one of its children is the page they are on. */
export function isBranchOpen(
  itemId: string,
  active: ActiveNav,
  sidebar: Pick<SidebarPreferences, 'openBranches'>,
): boolean {
  return (
    sidebar.openBranches.includes(itemId) || (active.itemId === itemId && active.childId !== null)
  );
}
