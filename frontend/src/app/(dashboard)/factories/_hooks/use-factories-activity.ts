'use client';

/** @tier 3: factories-scoped. What every factory of the list did, read again while the page shows. */

import { useEffect, useState } from 'react';
import type { FactoryActivity } from '@keelgate/shared/api';
import { readActivity } from '../_services/factories-api';

/** A list reads as many answers as it has factories, so less often than the page of one. */
const EVERY_MS = 60_000;

/** The figures by the factory's id. A factory without an entry is being read; null could not be. */
export type FactoryFigures = ReadonlyMap<string, FactoryActivity | null>;

export function useFactoriesActivity(ids: readonly string[]): FactoryFigures {
  const [figures, setFigures] = useState<FactoryFigures>(new Map());
  const key = ids.join(',');
  useEffect(() => {
    if (!key) return;
    let open = true;
    const load = () => {
      for (const id of key.split(',')) {
        void readActivity(id).then((res) => {
          if (!open) return;
          // What was read stays when a later read fails.
          setFigures((known) =>
            new Map(known).set(id, res.ok ? res.data : (known.get(id) ?? null)),
          );
        });
      }
    };
    load();
    const whenVisible = () => {
      if (document.visibilityState === 'visible') load();
    };
    const timer = window.setInterval(whenVisible, EVERY_MS);
    document.addEventListener('visibilitychange', whenVisible);
    return () => {
      open = false;
      window.clearInterval(timer);
      document.removeEventListener('visibilitychange', whenVisible);
    };
  }, [key]);
  return figures;
}
