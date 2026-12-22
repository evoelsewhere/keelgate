/**
 * @tier 3 — triggers-scoped test support. jsdom's inert `matchMedia` reports a narrow screen, so
 * `useIsDesktop` is false and the lists render as cards. Call `mockViewport(true)` in a test (or
 * its `beforeEach`) to get the desktop tables, and `vi.restoreAllMocks()` afterwards.
 */
import { vi } from 'vitest';

export function mockViewport(desktop: boolean): void {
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
