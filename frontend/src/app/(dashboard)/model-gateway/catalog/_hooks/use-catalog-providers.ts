'use client';

import { useCallback, useEffect, useState } from 'react';
import type {
  ProviderModel as ApiProviderModel,
  ProviderStatusWire,
} from '../../_services/catalog-server';
import { listProviderModels, listProviders } from '../_utils/providers-api';

const PENDING_POLL_MS = 3000;
const PENDING_POLLS = 10;

/**
 * The providers and their models, as the page loaded them and as they are after
 * a change made here. A failed refresh keeps what is on screen. While a provider
 * is connecting, the lists are read again for a short while.
 */
export function useCatalogProviders(
  initialProviders: ProviderStatusWire[],
  initialProviderModels: ApiProviderModel[],
) {
  const [providers, setProviders] = useState(initialProviders);
  const [providerModels, setProviderModels] = useState(initialProviderModels);
  const [polls, setPolls] = useState(0);

  const reload = useCallback(async () => {
    const [list, models] = await Promise.all([listProviders(), listProviderModels()]);
    if (list.ok) setProviders(list.data.data ?? []);
    if (models.ok) setProviderModels(models.data.data ?? []);
  }, []);

  /** Reads both lists after a change, and watches a connecting provider again. */
  const refresh = useCallback(async () => {
    setPolls(0);
    await reload();
  }, [reload]);

  const pending = providers.some((p) => p.status === 'pending');
  useEffect(() => {
    if (!pending || polls >= PENDING_POLLS) return;
    const timer = setTimeout(() => {
      void reload().finally(() => setPolls((n) => n + 1));
    }, PENDING_POLL_MS);
    return () => clearTimeout(timer);
  }, [pending, polls, reload]);

  return { providers, providerModels, refresh };
}
