'use client';

// ── ModelsContext ─────────────────────────────────────────────────────────────
//
// Provides the ModelsStateShape to any component inside the models page tree
// without prop-drilling. The RSC page passes `initialData` to `ModelsProvider`
// which bootstraps `useModels` synchronously — no useEffect hydration flash.

import { createContext, useCallback, useContext, useMemo } from 'react';
import { useModels } from '../_hooks/use-models';
import type { ModelsStateShape } from '../_hooks/use-models';
import type { ModelRow } from '../_types';
import { usePreferences } from '../../_preferences/preferences-context';

// ── Context ───────────────────────────────────────────────────────────────────

const ModelsContext = createContext<ModelsStateShape | null>(null);

// ── Provider ──────────────────────────────────────────────────────────────────

interface ModelsProviderProps {
  initialData: ModelRow[];
  initialError: string | null;
  children: React.ReactNode;
}

export function ModelsProvider({ initialData, initialError, children }: ModelsProviderProps) {
  const { preferences, updatePreferences } = usePreferences();

  const state = useModels(initialData, initialError);
  const { favouriteModels } = preferences.modelGateway;
  const favourites = useMemo(() => new Set(favouriteModels), [favouriteModels]);
  const toggleFavourite = useCallback(
    (id: string) =>
      updatePreferences((prev) => {
        const { favouriteModels: had } = prev.modelGateway;
        return {
          ...prev,
          modelGateway: {
            favouriteModels: had.includes(id) ? had.filter((x) => x !== id) : [...had, id],
          },
        };
      }),
    [updatePreferences],
  );
  return (
    <ModelsContext.Provider value={{ ...state, favourites, toggleFavourite }}>
      {children}
    </ModelsContext.Provider>
  );
}

// ── Consumer hook ─────────────────────────────────────────────────────────────

/**
 * useModelsContext
 *
 * Must be called inside a `<ModelsProvider>` subtree. Throws a clear error
 * if called outside to prevent silent null-access bugs.
 */
export function useModelsContext(): ModelsStateShape {
  const ctx = useContext(ModelsContext);
  if (!ctx) {
    throw new Error('useModelsContext must be used inside <ModelsProvider>');
  }
  return ctx;
}
