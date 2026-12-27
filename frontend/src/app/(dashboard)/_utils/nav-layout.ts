import { hasScopeCovering, hasScopeWithin } from '@keelgate/lib/permissions';
import type { NavGroup, NavPage, NavPlace } from './nav-entries';

/**
 * The navigation for one viewer: `NAV_GROUPS` filtered by their scopes, and where they are in it.
 * Pure, so the sidebar, the top bar, the search and the tests share it.
 */

// ─── Types ────────────────────────────────────────────────────────────────────

export interface ResolvedPlace extends Omit<NavPlace, 'pages'> {
  /** The page the place leads to: the first that the viewer may open. */
  href: string;
  /** The pages the viewer may open, one at least. */
  pages: NavPage[];
}

export interface ResolvedGroup extends Omit<NavGroup, 'places'> {
  places: ResolvedPlace[];
}

/** Where the viewer is: the path, and the `tab` query of a path that several pages share. */
export interface NavHere {
  pathname: string;
  tab: string | null;
}

export interface ActiveNav {
  place: ResolvedPlace;
  page: NavPage;
  /** The viewer is on the page itself, not on one beneath it. */
  exact: boolean;
}

// ─── Scopes ───────────────────────────────────────────────────────────────────

/** Whether the viewer's scopes admit the entry. An entry with no `requiredScope` is open to all. */
export function isEntryVisible(
  entry: Pick<NavPage, 'requiredScope' | 'allowNarrowerScope' | 'orWithin'>,
  scopes: readonly string[],
): boolean {
  if ([entry.orWithin ?? []].flat().some((scope) => hasScopeWithin([...scopes], scope)))
    return true;
  const holds = entry.allowNarrowerScope ? hasScopeWithin : hasScopeCovering;
  return [entry.requiredScope ?? []].flat().every((scope) => holds([...scopes], scope));
}

// ─── Resolve ──────────────────────────────────────────────────────────────────

/**
 * The places the viewer may open. A place stays while one of its pages is open to them and leads to
 * the first of those. A group with nothing left goes.
 */
export function resolveNav(model: readonly NavGroup[], scopes: readonly string[]): ResolvedGroup[] {
  return model.flatMap((group): ResolvedGroup[] => {
    const places = group.places.flatMap((place): ResolvedPlace[] => {
      const pages = place.pages.filter((page) => isEntryVisible(page, scopes));
      const [first] = pages;
      return first ? [{ ...place, pages, href: first.href }] : [];
    });
    return places.length > 0 ? [{ ...group, places }] : [];
  });
}

// ─── Where the viewer is ──────────────────────────────────────────────────────

export function splitHref(href: string): { path: string; tab: string | null } {
  const [path = '', query = ''] = href.split('?');
  return { path, tab: new URLSearchParams(query).get('tab') };
}

function underPath(pathname: string, prefix: string): boolean {
  const base = prefix.endsWith('/') ? prefix.slice(0, -1) : prefix;
  return pathname === base || pathname.startsWith(`${base}/`);
}

/** The address says which page it is only when a page has the `tab` that is open. */
const OTHER_TAB = 0;

/** How closely the page fits where the viewer is: longer is closer, null is not at all. */
function fit(page: NavPage, here: NavHere): number | null {
  const { path, tab } = splitHref(page.href);
  const lengths = (page.alsoActiveOn ?? [])
    .filter((prefix) => underPath(here.pathname, prefix))
    .map((prefix) => prefix.length);
  if (underPath(here.pathname, path)) {
    if (tab === null) lengths.push(path.length);
    else lengths.push(here.pathname === path && here.tab === tab ? path.length + 1 : OTHER_TAB);
  }
  return lengths.length > 0 ? Math.max(...lengths) : null;
}

/** The place and page the viewer is on, or null on a page the navigation does not hold. */
export function findActive(groups: readonly ResolvedGroup[], here: NavHere): ActiveNav | null {
  let best: { place: ResolvedPlace; page: NavPage; score: number } | null = null;
  for (const place of groups.flatMap((group) => group.places)) {
    for (const page of place.pages) {
      const score = fit(page, here);
      if (score !== null && (best === null || score > best.score)) best = { place, page, score };
    }
  }
  if (best === null) return null;
  const { place, page } = best;
  return { place, page, exact: splitHref(page.href).path === here.pathname };
}
