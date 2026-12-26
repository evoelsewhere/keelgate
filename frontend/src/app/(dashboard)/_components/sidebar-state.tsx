'use client';

/**
 * @tier 3 — dashboard-scoped. The state of the dashboard shell's sidebar: the drawer below `lg`,
 * the icon rail, and what the viewport allows.
 */

import { createContext, useCallback, useContext, useMemo, useState, type ReactNode } from 'react';
import { usePreferences } from '../_preferences/preferences-context';
import { SIDEBAR_DEFAULTS } from '../_preferences/preferences.schema';
import { LG_QUERY, MD_QUERY, useMediaQuery } from './use-media-query';

// ── Types ─────────────────────────────────────────────────────────────────────

/** What the sidebar shows: the full labels, or icons only. The drawer is always `full`. */
export type SidebarMode = 'full' | 'rail';

interface SidebarStateContextValue {
  /** The drawer (phone and tablet) is open. */
  isOpen: boolean;
  open: () => void;
  close: () => void;
  toggle: () => void;
  /** The fixed sidebar's form: the rail below `lg` or when the person folded it. */
  mode: SidebarMode;
  /** The person folded the sidebar (a saved preference; it takes effect from `lg`). */
  collapsed: boolean;
  /** Folds or unfolds the sidebar; below `lg`, where it cannot unfold, opens the drawer. */
  toggleCollapsed: () => void;
  /** The full sidebar's width in pixels (a saved preference). */
  width: number;
  setWidth: (width: number) => void;
  /** The viewport is wide enough for the fixed sidebar (from `md`). */
  hasFixedSidebar: boolean;
}

// ── Context ───────────────────────────────────────────────────────────────────

const SidebarStateContext = createContext<SidebarStateContextValue>({
  isOpen: false,
  open: () => {},
  close: () => {},
  toggle: () => {},
  mode: 'full',
  collapsed: false,
  toggleCollapsed: () => {},
  width: SIDEBAR_DEFAULTS.width,
  setWidth: () => {},
  hasFixedSidebar: true,
});

// ── Provider ──────────────────────────────────────────────────────────────────

export function SidebarStateProvider({ children }: { children: ReactNode }) {
  const { preferences, updatePreferences } = usePreferences();
  const { collapsed, width } = preferences.sidebar;

  const [isOpen, setIsOpen] = useState(false);

  // The server cannot know the width, so it renders the form the saved preference asks for and
  // the first client render agrees. A wide screen is assumed: only a narrower one changes it, once.
  const wide = useMediaQuery(LG_QUERY, true);
  const hasFixedSidebar = useMediaQuery(MD_QUERY, true);

  const mode: SidebarMode = collapsed || !wide ? 'rail' : 'full';

  const open = useCallback(() => setIsOpen(true), []);
  const close = useCallback(() => setIsOpen(false), []);
  const toggle = useCallback(() => setIsOpen((v) => !v), []);

  const toggleCollapsed = useCallback(() => {
    if (!wide) {
      setIsOpen(true);
      return;
    }
    updatePreferences((prev) => ({
      ...prev,
      sidebar: { ...prev.sidebar, collapsed: !prev.sidebar.collapsed },
    }));
  }, [wide, updatePreferences]);

  const setWidth = useCallback(
    (next: number) =>
      updatePreferences((prev) => ({ ...prev, sidebar: { ...prev.sidebar, width: next } })),
    [updatePreferences],
  );

  // The drawer is a modal Radix Dialog that locks body scroll and traps focus while open; the
  // `lg:hidden` classes only hide it visually. Without this, opening the drawer on a phone and
  // then widening to desktop (rotate, resize, responsive devtools) would leave the desktop layout
  // scroll-locked and focus-trapped on hidden content, with no visible way to close it.
  const [wasWide, setWasWide] = useState(wide);
  if (wasWide !== wide) {
    setWasWide(wide);
    if (wide && isOpen) setIsOpen(false);
  }

  const value = useMemo(
    () => ({
      isOpen,
      open,
      close,
      toggle,
      mode,
      collapsed,
      toggleCollapsed,
      width,
      setWidth,
      hasFixedSidebar,
    }),
    [
      isOpen,
      open,
      close,
      toggle,
      mode,
      collapsed,
      toggleCollapsed,
      width,
      setWidth,
      hasFixedSidebar,
    ],
  );

  return <SidebarStateContext.Provider value={value}>{children}</SidebarStateContext.Provider>;
}

// ── Hook ──────────────────────────────────────────────────────────────────────

export function useSidebarState(): SidebarStateContextValue {
  return useContext(SidebarStateContext);
}
