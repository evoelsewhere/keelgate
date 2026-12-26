'use client';

/** @tier 3: factories-scoped. What a person can do with a factory's repository, and how the last try went. */

import { useState } from 'react';
import type { RepositoryImport } from '@keelgate/shared/api';
import type { WriteResult } from '@keelgate/lib/write-request';
import { applyImport, disconnectImport, followImport } from '../_services/factories-api';

export type FactoryAction = 'sync' | 'follow' | 'replace' | 'disconnect';

export interface FactoryActions {
  busy: FactoryAction | null;
  /** What failed and why. */
  problem: { action: FactoryAction; message: string } | null;
  forget: () => void;
  /** Resolves with whether it worked. */
  sync: () => Promise<boolean>;
  follow: (on: boolean) => Promise<boolean>;
  /** Applies the branch and lets these items, as "agents/po", take the place of those that have their names. */
  replace: (items: string[]) => Promise<boolean>;
  disconnect: () => Promise<boolean>;
}

export function useFactoryActions(
  id: string,
  onChange: (next: RepositoryImport) => void,
): FactoryActions {
  const [busy, setBusy] = useState<FactoryAction | null>(null);
  const [problem, setProblem] = useState<FactoryActions['problem']>(null);

  async function run<T>(
    action: FactoryAction,
    send: Promise<WriteResult<T>>,
    done?: (data: T) => void,
  ) {
    setBusy(action);
    setProblem(null);
    const res = await send;
    setBusy(null);
    if (!res.ok) {
      setProblem({ action, message: res.message });
      return false;
    }
    done?.(res.data);
    return true;
  }

  return {
    busy,
    problem,
    forget: () => setProblem(null),
    sync: () => run('sync', applyImport(id), onChange),
    follow: (on) => run('follow', followImport(id, on), onChange),
    replace: (items) => run('replace', applyImport(id, items), onChange),
    disconnect: () => run('disconnect', disconnectImport(id)),
  };
}
