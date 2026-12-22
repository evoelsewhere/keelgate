/**
 * Drives `window.matchMedia` for a test of a responsive branch. jsdom has no layout, and the
 * shared setup stubs every query as not matching, so a component reads as a narrow screen until a
 * test says otherwise. `useIsWide` asks for `(min-width: 768px)`; any `min-width` query is answered
 * from the width given, so a test can stand for a phone, a tablet or a desktop.
 *
 * Restore with `vi.restoreAllMocks()` in `afterEach`.
 */
import { vi } from 'vitest';

export function setViewportWidth(width: number): void {
  vi.spyOn(window, 'matchMedia').mockImplementation((query: string) => {
    const min = /\(min-width:\s*(\d+)px\)/.exec(query);
    const max = /\(max-width:\s*(\d+)px\)/.exec(query);
    const matches =
      (min ? width >= Number(min[1]) : true) && (max ? width <= Number(max[1]) : true);
    return {
      matches,
      media: query,
      onchange: null,
      addEventListener: () => {},
      removeEventListener: () => {},
      addListener: () => {},
      removeListener: () => {},
      dispatchEvent: () => false,
    } as MediaQueryList;
  });
}

/** The widths the portal is checked at. */
export const VIEWPORT = { phone: 360, tablet: 768, desktop: 1280 } as const;
