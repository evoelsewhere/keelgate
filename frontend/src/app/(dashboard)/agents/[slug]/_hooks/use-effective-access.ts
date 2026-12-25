'use client';

// Holds what an agent may reach as the platform resolves it: its own settings and those of its
// environments together. Read again whenever the agent changes.

import { useCallback, useEffect, useState } from 'react';
import type { EffectiveAccess } from '@keelgate/shared/api';
import type { AgentTypeRow } from '../../_types';
import { fetchEffectiveAccess } from '../_services/agent-detail-api';

export function useEffectiveAccess({ id, updatedAt }: Pick<AgentTypeRow, 'id' | 'updatedAt'>): {
  /** Null while it loads and after a failed read. */
  access: EffectiveAccess | null;
  failed: boolean;
  retry: () => void;
} {
  const key = `${id}/${updatedAt}`;
  const [answer, setAnswer] = useState<{ key: string; access: EffectiveAccess | null } | null>(
    null,
  );
  const [attempt, setAttempt] = useState(0);

  useEffect(() => {
    let cancelled = false;
    void fetchEffectiveAccess(id).then(({ access }) => {
      if (!cancelled) setAnswer({ key, access });
    });
    return () => {
      cancelled = true;
    };
  }, [id, key, attempt]);

  const retry = useCallback(() => {
    setAnswer(null);
    setAttempt((n) => n + 1);
  }, []);

  // An answer about the agent before an edit is not shown for the one after it.
  const current = answer?.key === key ? answer : null;
  return {
    access: current?.access ?? null,
    failed: current !== null && current.access === null,
    retry,
  };
}
