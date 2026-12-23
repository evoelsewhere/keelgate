'use client';

import { useCallback, useEffect, useState } from 'react';
import type { RunWithAttribution } from '@keelgate/shared/api';
import { fetchRunsPage } from '@keelgate/app/(dashboard)/runs/_services/runs-api';

/** The viewer's own runs, newest first. */
export interface OwnRuns {
  runs: RunWithAttribution[];
  error: string | null;
  loaded: boolean;
  /** Reads the runs again. */
  retry?: () => void;
}

/** The 30 newest runs the viewer started, read on mount and again on `retry`. */
export function useOwnRuns(): OwnRuns {
  const [own, setOwn] = useState<OwnRuns>({ runs: [], error: null, loaded: false });
  const [attempt, setAttempt] = useState(0);
  useEffect(() => {
    let live = true;
    void fetchRunsPage(new URLSearchParams({ created_by: 'me', limit: '30' })).then(
      ({ page, error }) => {
        if (live) setOwn({ runs: page?.runs ?? [], error, loaded: true });
      },
    );
    return () => {
      live = false;
    };
  }, [attempt]);
  const retry = useCallback(() => {
    setOwn({ runs: [], error: null, loaded: false });
    setAttempt((n) => n + 1);
  }, []);
  return { ...own, retry };
}
