'use client';

import { useEffect, useState } from 'react';
import type { Integration } from '@keelgate/shared/api';
import { fetchIntegration } from '../_services/integrations-api';
import { useLoad, type Load } from './use-load';

export const CONNECT_POLL_MS = 2000;
/** One minute of polls. */
export const CONNECT_POLLS = 30;

export interface IntegrationLoad {
  load: Load<Integration>;
  /** Takes the item a change answered with, or reads it again when there is none. */
  setIntegration: (next?: Integration) => Promise<void>;
  retry: () => void;
  /** It stayed connecting for as long as the page watches it. */
  stillConnecting: boolean;
}

/** One integration. While it is connecting, it is read again for a short while. */
export function useIntegration(name: string): IntegrationLoad {
  const [attempt, setAttempt] = useState(0);
  const first = useLoad(name, fetchIntegration, attempt);
  const [newer, setNewer] = useState<Integration | null>(null);
  const [polls, setPolls] = useState(0);

  const load: Load<Integration> =
    first.status === 'ready' && newer ? { status: 'ready', data: newer } : first;
  const connecting = load.status === 'ready' && load.data.state === 'connecting';

  useEffect(() => {
    if (!connecting || polls >= CONNECT_POLLS) return;
    const controller = new AbortController();
    const timer = setTimeout(() => {
      void fetchIntegration(name, controller.signal).then((result) => {
        if (controller.signal.aborted) return;
        if (result.data) setNewer(result.data);
        setPolls((n) => n + 1);
      });
    }, CONNECT_POLL_MS);
    return () => {
      clearTimeout(timer);
      controller.abort();
    };
  }, [name, connecting, polls]);

  async function setIntegration(next?: Integration) {
    const data = next ?? (await fetchIntegration(name, new AbortController().signal)).data;
    if (!data) return;
    setPolls(0);
    setNewer(data);
  }

  return {
    load,
    setIntegration,
    retry: () => setAttempt((n) => n + 1),
    stillConnecting: connecting && polls >= CONNECT_POLLS,
  };
}
