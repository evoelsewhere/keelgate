'use client';

/** @tier 3 · triggers-scoped. The tools a new source can be made for by a template. */

import { useEffect, useState } from 'react';
import type { SourceTemplate } from '@keelgate/shared/api';
import { fetchSourceTemplates } from '../../_services/triggers-api';

/** Empty until they load. `failed` says that they did not. */
export function useSourceTemplates(enabled: boolean): {
  templates: SourceTemplate[];
  failed: boolean;
} {
  const [state, setState] = useState<{ templates: SourceTemplate[]; failed: boolean }>({
    templates: [],
    failed: false,
  });
  useEffect(() => {
    if (!enabled) return;
    let live = true;
    void fetchSourceTemplates().then(({ templates, error }) => {
      if (live) setState({ templates, failed: error !== null });
    });
    return () => {
      live = false;
    };
  }, [enabled]);
  return state;
}
