'use client';

/** @tier 3 — dashboard-shell-scoped. Promote to src/components/ if a second feature needs this. */
import { useSyncExternalStore } from 'react';

/**
 * Whether a CSS media query matches, kept current as the window changes. `serverValue` is what the
 * server render and the hydration pass use, so the first paint agrees with the server.
 */
export function useMediaQuery(query: string, serverValue = false): boolean {
  return useSyncExternalStore(
    (onChange) => {
      const mq = window.matchMedia(query);
      mq.addEventListener('change', onChange);
      return () => mq.removeEventListener('change', onChange);
    },
    () => window.matchMedia(query).matches,
    () => serverValue,
  );
}

/** Tailwind `md`: below it the sidebar is a drawer. */
export const MD_QUERY = '(min-width: 768px)';
/** Tailwind `lg`: from it the sidebar is full width unless the person folded it. */
export const LG_QUERY = '(min-width: 1024px)';
