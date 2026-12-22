/**
 * Unit tests for the sidebar-state context.
 *
 * Covers the open/close/toggle API, the responsive auto-close (the drawer must force itself shut
 * once the viewport reaches `lg` (1024 px), because it is a modal Radix Dialog whose `lg:hidden`
 * classes only hide it visually while it keeps body scroll locked and focus trapped), the rail
 * form, the saved fold preference.
 *
 * `window.matchMedia` is replaced per-test with a controllable fake so we can simulate the
 * viewport crossing the breakpoints, then restored afterwards.
 */
import type { ReactNode } from 'react';
import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import { act, renderHook } from '@testing-library/react';
import { PreferencesProvider, usePreferences } from '../_preferences/preferences-context';
import { mergeWithDefaults } from '../_preferences/preferences.schema';
import { SidebarStateProvider, useSidebarState } from './sidebar-state';

// ── Controllable matchMedia fake ────────────────────────────────────────────────

type Listener = () => void;

interface Viewport {
  /** At least 1024 px wide. */
  lg: boolean;
  /** At least 768 px wide. */
  md: boolean;
}

function installMatchMedia(initial: Partial<Viewport> = {}) {
  const state: Viewport = { lg: false, md: false, ...initial };
  const listeners = new Set<Listener>();
  const keyOf = (query: string): keyof Viewport => (query.includes('1024px') ? 'lg' : 'md');

  window.matchMedia = vi.fn((query: string) => ({
    get matches() {
      return state[keyOf(query)];
    },
    media: query,
    onchange: null,
    addEventListener: (_: string, cb: Listener) => listeners.add(cb),
    removeEventListener: (_: string, cb: Listener) => listeners.delete(cb),
    addListener: (cb: Listener) => listeners.add(cb),
    removeListener: (cb: Listener) => listeners.delete(cb),
    dispatchEvent: () => false,
  })) as unknown as typeof window.matchMedia;

  return {
    /** Simulate the viewport changing and fire the change event. */
    set(next: Partial<Viewport>) {
      Object.assign(state, next);
      listeners.forEach((cb) => cb());
    },
  };
}

function renderProvider(saved: Record<string, unknown> = {}) {
  const wrapper = ({ children }: { children: ReactNode }) => (
    <PreferencesProvider initialPreferences={mergeWithDefaults({ sidebar: saved })}>
      <SidebarStateProvider>{children}</SidebarStateProvider>
    </PreferencesProvider>
  );
  return renderHook(
    () => ({ state: useSidebarState(), prefs: usePreferences().preferences.sidebar }),
    { wrapper },
  );
}

// ── Tests ───────────────────────────────────────────────────────────────────────

describe('SidebarStateProvider / useSidebarState', () => {
  let originalMatchMedia: typeof window.matchMedia;

  beforeEach(() => {
    originalMatchMedia = window.matchMedia;
  });

  afterEach(() => {
    window.matchMedia = originalMatchMedia;
  });

  describe('open/close/toggle', () => {
    it('starts closed', () => {
      installMatchMedia();
      const { result } = renderProvider();
      expect(result.current.state.isOpen).toBe(false);
    });

    it('open() opens and close() closes', () => {
      installMatchMedia();
      const { result } = renderProvider();

      act(() => result.current.state.open());
      expect(result.current.state.isOpen).toBe(true);

      act(() => result.current.state.close());
      expect(result.current.state.isOpen).toBe(false);
    });

    it('toggle() flips the current state', () => {
      installMatchMedia();
      const { result } = renderProvider();

      act(() => result.current.state.toggle());
      expect(result.current.state.isOpen).toBe(true);

      act(() => result.current.state.toggle());
      expect(result.current.state.isOpen).toBe(false);
    });
  });

  describe('responsive auto-close', () => {
    it('forces the drawer closed when the viewport grows to >= lg', () => {
      const mq = installMatchMedia({ md: true }); // a tablet
      const { result } = renderProvider();

      act(() => result.current.state.open());
      expect(result.current.state.isOpen).toBe(true);

      // Viewport widens past the lg breakpoint (rotate / resize / devtools).
      act(() => mq.set({ lg: true }));
      expect(result.current.state.isOpen).toBe(false);
    });

    it('does not reopen when the viewport shrinks back below lg', () => {
      const mq = installMatchMedia({ md: true });
      const { result } = renderProvider();

      act(() => mq.set({ lg: true })); // cross to desktop
      act(() => mq.set({ lg: false })); // shrink back to a tablet
      expect(result.current.state.isOpen).toBe(false);
    });
  });

  describe('mode', () => {
    it('is full on a desktop and the icon rail on a tablet', () => {
      const mq = installMatchMedia({ lg: true, md: true });
      const { result } = renderProvider();
      expect(result.current.state.mode).toBe('full');

      act(() => mq.set({ lg: false }));
      expect(result.current.state.mode).toBe('rail');
    });

    it('is the rail on a desktop when the viewer folded the sidebar', () => {
      installMatchMedia({ lg: true, md: true });
      const { result } = renderProvider({ collapsed: true });
      expect(result.current.state.collapsed).toBe(true);
      expect(result.current.state.mode).toBe('rail');
    });
  });

  describe('toggleCollapsed', () => {
    it('folds and unfolds the sidebar and saves it with the preferences', () => {
      installMatchMedia({ lg: true, md: true });
      const { result } = renderProvider();

      act(() => result.current.state.toggleCollapsed());
      expect(result.current.state.mode).toBe('rail');
      expect(result.current.prefs.collapsed).toBe(true);

      act(() => result.current.state.toggleCollapsed());
      expect(result.current.state.mode).toBe('full');
      expect(result.current.prefs.collapsed).toBe(false);
    });

    it('opens the drawer instead on a tablet, where the sidebar cannot unfold', () => {
      installMatchMedia({ md: true });
      const { result } = renderProvider();

      act(() => result.current.state.toggleCollapsed());
      expect(result.current.state.isOpen).toBe(true);
      expect(result.current.prefs.collapsed).toBe(false);
    });
  });
});
