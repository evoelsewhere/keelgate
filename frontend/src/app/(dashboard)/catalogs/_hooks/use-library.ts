'use client';

import { useCallback, useEffect, useEffectEvent, useMemo, useRef, useState } from 'react';
import { useSearchParams } from 'next/navigation';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { usePreferences } from '../../_preferences/preferences-context';
import { fetchLibrary } from '../_services/skills-api';
import {
  EMPTY_LIBRARY,
  WHOLE_LIBRARY,
  browseQuery,
  skillKey,
  toBrowse,
  toSearch,
  toTab,
  toggleFavouriteKey,
  type LibraryBrowse,
  type LibraryItem,
  type LibraryPage,
  type SkillsLoadError,
} from '../_types';

export type LoadStatus = 'loading' | 'success' | 'error';

/** The page the server rendered: the filters of its address and what they show. */
export interface InitialLibrary {
  browse: LibraryBrowse;
  page: LibraryPage;
  error: SkillsLoadError | null;
}

export interface LibraryState {
  /** The filters of the latest request. The address holds the same. */
  browse: LibraryBrowse;
  /** The page on screen, which lags `browse` while the next one loads. */
  page: LibraryPage;
  status: LoadStatus;
  error: SkillsLoadError | null;
  /** The viewer's favourites as `marketplace:path` keys, from the preferences document. */
  favourites: Set<string>;
  toggleFavourite(key: string): void;
  /** The search box text. It becomes the search 300 ms after the last change. */
  searchText: string;
  setSearchText(text: string): void;
  /** Changes some filters and goes to the first page. */
  filter(changes: Partial<Omit<LibraryBrowse, 'page'>>): void;
  clearFilters(): void;
  goToPage(page: number): void;
  retry(): void;
}

/** How long a search waits after the last keystroke; the bundle wizard's search uses it too. */
export const SEARCH_DEBOUNCE_MS = 300;

/** The filters in the address bar, or null during the server render and off the library. */
function browseFromLocation(): LibraryBrowse | null {
  if (typeof window === 'undefined' || window.location.pathname !== APP_ROUTES.catalogs.root) {
    return null;
  }
  return toBrowse(Object.fromEntries(new URLSearchParams(window.location.search)));
}

const sameBrowse = (a: LibraryBrowse, b: LibraryBrowse) => browseQuery(a) === browseQuery(b);

const isFavourite = (item: LibraryItem, favourites: Set<string>) =>
  item.kind === 'skill' && favourites.has(skillKey(item.skill));

/**
 * The server renders the page that the address names. Each later change writes the address with
 * replaceState and fetches that one page through the BFF.
 */
export function useLibrary(initial: InitialLibrary): LibraryState {
  const { preferences, updatePreferences, flush } = usePreferences();
  const favouriteKeys = preferences.skills.favouriteSkills;
  // Browser Back restores the props of the first render while the address holds later filters. The
  // address wins: its page loads on mount.
  const [restored] = useState(() => {
    const fromLocation = browseFromLocation();
    return fromLocation && !initial.error && !sameBrowse(fromLocation, initial.browse)
      ? fromLocation
      : null;
  });
  const [browse, setBrowse] = useState(restored ?? initial.browse);
  const [page, setPage] = useState(restored ? EMPTY_LIBRARY : initial.page);
  const [error, setError] = useState(restored ? null : initial.error);
  const [status, setStatus] = useState<LoadStatus>(
    restored ? 'loading' : initial.error ? 'error' : 'success',
  );
  // Null until the user types; until then the box shows the search the address restored.
  const [typed, setTyped] = useState<string | null>(null);
  const searchText = typed ?? browse.search;
  const inFlight = useRef<AbortController | null>(null);

  const fetchPage = useCallback((next: LibraryBrowse, ready: Promise<void> = Promise.resolve()) => {
    // A newer request aborts this one: only the latest page reaches the screen.
    inFlight.current?.abort();
    const controller = new AbortController();
    inFlight.current = controller;

    void ready
      .then(() => (controller.signal.aborted ? null : fetchLibrary(next, controller.signal)))
      .then((result) => {
        if (!result || controller.signal.aborted) return;
        setError(result.error);
        setPage(result.data ?? EMPTY_LIBRARY);
        setStatus(result.error ? 'error' : 'success');
      });
  }, []);

  const load = useCallback(
    (next: LibraryBrowse) => {
      const tab = toTab(new URLSearchParams(window.location.search).get('tab'));
      window.history.replaceState(null, '', `${APP_ROUTES.catalogs.root}${browseQuery(next, tab)}`);
      setBrowse(next);
      setStatus('loading');
      setError(null);
      // The BFF reads the stored favourites. A favourite added a moment ago is saved first.
      fetchPage(next, next.show === 'favourites' ? flush() : undefined);
    },
    [fetchPage, flush],
  );

  useEffect(() => {
    if (restored) fetchPage(restored);
    const requests = inFlight;
    return () => requests.current?.abort();
  }, [restored, fetchPage]);

  // A link to this page, such as the sidebar's, changes the address without a press on a filter. The
  // address wins then too. Next also hands over new props where nothing but our own replaceState
  // happened, so only the address tells.
  const address = useSearchParams()?.toString();
  const followAddress = useEffectEvent(() => {
    const here = browseFromLocation();
    if (!here || sameBrowse(here, browse)) return;
    setBrowse(here);
    setTyped(null);
    setError(null);
    setStatus('loading');
    fetchPage(here);
  });
  useEffect(() => followAddress(), [address, initial]);

  useEffect(() => {
    const search = toSearch(typed);
    if (typed === null || search === browse.search) return;
    const timer = setTimeout(() => load({ ...browse, search, page: 1 }), SEARCH_DEBOUNCE_MS);
    return () => clearTimeout(timer);
  }, [typed, browse, load]);

  const toggleFavourite = useCallback(
    (key: string) => updatePreferences((prev) => toggleFavouriteKey(prev, key)),
    [updatePreferences],
  );

  const filter = useCallback(
    (changes: Partial<Omit<LibraryBrowse, 'page'>>) => load({ ...browse, ...changes, page: 1 }),
    [browse, load],
  );

  const clearFilters = useCallback(() => {
    setTyped(null);
    load(WHOLE_LIBRARY);
  }, [load]);

  const goToPage = useCallback((next: number) => load({ ...browse, page: next }), [browse, load]);

  const retry = useCallback(() => load(browse), [browse, load]);

  const favourites = useMemo(() => new Set(favouriteKeys), [favouriteKeys]);
  // A skill that stops being a favourite leaves the favourites at once.
  const shown = useMemo(() => {
    if (browse.show !== 'favourites') return page;
    const items = page.items.filter((item) => isFavourite(item, favourites));
    const gone = page.items.length - items.length;
    if (gone === 0) return page;
    const kinds = { ...page.kinds, skill: page.kinds.skill - gone };
    return { ...page, items, kinds, total: page.total - gone };
  }, [browse.show, page, favourites]);

  return {
    browse,
    page: shown,
    status,
    error,
    favourites,
    toggleFavourite,
    searchText,
    setSearchText: setTyped,
    filter,
    clearFilters,
    goToPage,
    retry,
  };
}
