'use client';

import { useCallback, useState } from 'react';
import { useSearchParams } from 'next/navigation';

export interface SelectedFile {
  path: string | undefined;
  /** A line to show in the source, from a reference or a notice. */
  line: number | undefined;
  select: (path: string | undefined, line?: number) => void;
}

/** The selected file, kept in the address as `?file=` so that it can be shared. */
export function useSelectedFile(): SelectedFile {
  const fromUrl = useSearchParams()?.get('file') || undefined;
  const [state, setState] = useState<{ path?: string; line?: number; seen?: string }>({
    path: fromUrl,
    seen: fromUrl,
  });
  // A link or the back button changed the address.
  if (fromUrl !== state.seen) {
    setState(
      fromUrl === state.path ? { ...state, seen: fromUrl } : { path: fromUrl, seen: fromUrl },
    );
  }

  const select = useCallback((path: string | undefined, line?: number) => {
    setState((prev) => ({ ...prev, path, line }));
    const url = new URL(window.location.href);
    if (path) url.searchParams.set('file', path);
    else url.searchParams.delete('file');
    window.history.replaceState(null, '', url);
  }, []);

  return { path: state.path, line: state.line, select };
}
