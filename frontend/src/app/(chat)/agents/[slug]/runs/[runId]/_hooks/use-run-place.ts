'use client';

import { useState } from 'react';
import { useSearchParams } from 'next/navigation';
import { FILTERS, type Filter } from '../_lib/run-activity';

export const RUN_TABS = ['result', 'activity', 'changes'] as const;
export type RunTab = (typeof RUN_TABS)[number];

/** Where on the run's page the reader is. */
export interface RunPlace {
  /** Null while the address names no tab: the page then picks one by the run's state. */
  tab: RunTab | null;
  /** The filter of Activity. */
  show: Filter;
  /** The file that Changes was opened at. */
  file: string | null;
}

const oneOf = <T extends string>(all: readonly T[], value: string | null): T | undefined =>
  all.find((v) => v === value);

function placeIn(params: URLSearchParams): RunPlace {
  return {
    tab: oneOf(RUN_TABS, params.get('tab')) ?? null,
    show: oneOf(FILTERS, params.get('show')) ?? 'all',
    file: params.get('file'),
  };
}

/**
 * The reader's place, kept in the address, so that a link, a reload and Back open the same one. `go`
 * changes it in the entry of the browser's history that is open, as a tab is no page of its own;
 * `leave` adds an entry, for a link inside the page that a reader wants to come back from. Neither asks
 * the server for anything, and what else the address holds stays.
 */
export function useRunPlace(): {
  place: RunPlace;
  go: (next: Partial<RunPlace>) => void;
  leave: (next: Partial<RunPlace>) => void;
} {
  const search = useSearchParams()?.toString() ?? '';
  // What was just chosen shows at once: Next hands on a changed address when it has time for it.
  const [chosen, setChosen] = useState<{ search: string; place: RunPlace } | null>(null);
  if (chosen && chosen.search !== search) setChosen(null);
  const place = chosen?.search === search ? chosen.place : placeIn(new URLSearchParams(search));

  const move = (how: 'pushState' | 'replaceState', next: Partial<RunPlace>) => {
    const params = new URLSearchParams(window.location.search);
    const to = { ...place, file: null, ...next };
    const set = (key: string, value: string | null) =>
      value === null ? params.delete(key) : params.set(key, value);
    set('tab', to.tab);
    set('show', to.show === 'all' ? null : to.show);
    set('file', to.file);
    setChosen({ search, place: to });
    window.history[how](null, '', `${window.location.pathname}?${params}${window.location.hash}`);
  };
  return {
    place,
    go: (next) => move('replaceState', next),
    leave: (next) => move('pushState', next),
  };
}
