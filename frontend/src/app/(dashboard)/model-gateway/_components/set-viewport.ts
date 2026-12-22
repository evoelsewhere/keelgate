/**
 * Test helper for the responsive pages. jsdom has no layout, and the shared test setup answers every
 * media query with "no match", so a page renders its narrow (card) layout unless a test says
 * otherwise. `stubViewport(true)` makes `useIsDesktop()` true, as at 768 px and up. Call it in
 * `beforeEach` and restore with `vi.restoreAllMocks()` in `afterEach`.
 */
import { vi } from 'vitest';

export function stubViewport(desktop: boolean): void {
  vi.spyOn(window, 'matchMedia').mockImplementation(
    (query: string) =>
      ({
        matches: desktop,
        media: query,
        onchange: null,
        addEventListener: () => {},
        removeEventListener: () => {},
        addListener: () => {},
        removeListener: () => {},
        dispatchEvent: () => false,
      }) as MediaQueryList,
  );
}
