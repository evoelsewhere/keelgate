'use client';

import { createContext, useCallback, useContext, useEffect, useMemo, useState } from 'react';
import type { ReactNode } from 'react';

import type { UserPreferences } from './preferences.schema';
import { PreferencesSync, type PreferencesView } from './preferences-sync';

// ── Types ─────────────────────────────────────────────────────────────────────

interface PreferencesContextValue extends PreferencesView {
  /**
   * Apply a preferences update immediately (optimistic) and schedule a
   * debounced save of what it changed (500 ms).
   */
  updatePreferences: (updater: (prev: UserPreferences) => UserPreferences) => void;
  /** Sends a pending save at once and resolves when the last save has landed. */
  flush: () => Promise<void>;
}

// ── Context ───────────────────────────────────────────────────────────────────

const PreferencesContext = createContext<PreferencesContextValue | null>(null);

// ── Provider ──────────────────────────────────────────────────────────────────

let ofWindow = new PreferencesSync();

/** Starts again from what the server read, for tests. */
export function forgetLatestPreferences(): void {
  ofWindow.stop();
  ofWindow = new PreferencesSync();
}

interface PreferencesProviderProps {
  /** Null when the server could not read them. The browser reads them then. */
  initialPreferences: UserPreferences | null;
  children: ReactNode;
}

export function PreferencesProvider({ initialPreferences, children }: PreferencesProviderProps) {
  const [sync] = useState(() => ofWindow);
  const [initial] = useState(initialPreferences);
  const [view, setView] = useState(() => sync.view(initial));

  useEffect(() => sync.open(initial, setView), [sync, initial]);

  const updatePreferences = useCallback(
    (updater: (prev: UserPreferences) => UserPreferences) => sync.change(updater),
    [sync],
  );
  const flush = useCallback(() => sync.flush(), [sync]);
  const value = useMemo(
    () => ({ ...view, updatePreferences, flush }),
    [view, updatePreferences, flush],
  );

  return <PreferencesContext.Provider value={value}>{children}</PreferencesContext.Provider>;
}

// ── Hook ──────────────────────────────────────────────────────────────────────

export function usePreferences(): PreferencesContextValue {
  const ctx = useContext(PreferencesContext);
  if (!ctx) throw new Error('usePreferences must be used inside <PreferencesProvider>');
  return ctx;
}
