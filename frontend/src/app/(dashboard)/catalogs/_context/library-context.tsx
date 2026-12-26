'use client';

import { createContext, useContext } from 'react';
import { useLibrary, type InitialLibrary, type LibraryState } from '../_hooks/use-library';

const LibraryContext = createContext<LibraryState | null>(null);

export function LibraryProvider({
  initial,
  children,
}: {
  initial: InitialLibrary;
  children: React.ReactNode;
}) {
  return <LibraryContext.Provider value={useLibrary(initial)}>{children}</LibraryContext.Provider>;
}

export function useLibraryContext(): LibraryState {
  const ctx = useContext(LibraryContext);
  if (!ctx) throw new Error('useLibraryContext must be used inside <LibraryProvider>');
  return ctx;
}
