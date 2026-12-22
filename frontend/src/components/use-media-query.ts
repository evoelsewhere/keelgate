'use client';

/**
 * @tier 2 — App-level shared hook (no keelgate domain knowledge). Used by: agents, runs,
 * environments, events, skills.
 *
 * Whether the viewport is at least a width, kept current as it resizes. Layout that only CSS can
 * express stays in Hades props (`direction={{ base, md }}`, `Show`); this is for a page that swaps
 * a whole view, such as a table for a card list, where mounting both would double the DOM.
 *
 * The server and a runtime without `matchMedia` (jsdom) read as wide, so a page renders its
 * desktop view first and a narrow screen switches after hydration. (`useIsDesktop` is the same
 * switch at the same width with the opposite first paint and no `matchMedia` fallback.)
 */
import { useSyncExternalStore } from 'react';

/** The Tailwind `md` breakpoint, in px: below it a page uses its narrow layout. */
export const WIDE_BREAKPOINT = 768;
/**
 * The width from which a table of five or six columns fits beside the dashboard's side rail, at the
 * widths the table-layout guide checks (iPad Air landscape, 1180px, and up). Below it the page shows
 * cards, or a table with one stacked column.
 */
export const TABLE_BREAKPOINT = 1100;

const hasMatchMedia = () =>
  typeof window !== 'undefined' && typeof window.matchMedia === 'function';

/** Whether the media query matches; true where there is no `matchMedia` to ask. */
export function useMediaQuery(query: string): boolean {
  return useSyncExternalStore(
    (onChange) => {
      if (!hasMatchMedia()) return () => {};
      const mq = window.matchMedia(query);
      mq.addEventListener('change', onChange);
      return () => mq.removeEventListener('change', onChange);
    },
    () => (hasMatchMedia() ? window.matchMedia(query).matches : true),
    () => true,
  );
}

export function useMinWidth(px: number): boolean {
  return useMediaQuery(`(min-width: ${px}px)`);
}

/** True from the `md` breakpoint up: a tablet in portrait and wider. Rows and headers use it. */
export function useIsWide(): boolean {
  return useMinWidth(WIDE_BREAKPOINT);
}

/** True where a table's columns fit; below it a page shows cards in place of the table. */
export function useFitsTable(): boolean {
  return useMinWidth(TABLE_BREAKPOINT);
}
