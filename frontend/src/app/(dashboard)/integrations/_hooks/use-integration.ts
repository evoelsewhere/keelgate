'use client';

import { useEffect, useState } from 'react';
import type { Integration } from '@keelgate/shared/api';
import { fetchIntegration } from '../_services/integrations-api';
import { useLoad, type Load } from './use-load';

export const CONNECT_POLL_MS = 2000;
/** One minute of polls. */
export const CONNECT_POLLS = 30;

/** How often one that is checked is read again. The checks go on while its page is open. */
export const CHECK_POLL_MS = 60_000;

export interface IntegrationLoad {
  load: Load<Integration>;
  /** Takes the item a change answered with, or reads it again when there is none. */
  setIntegration: (next?: Integration) => Promise<void>;
  retry: () => void;
  /** It stayed connecting for as long as the page watches it. */
  stillConnecting: boolean;
}

/**
 * One integration. While it is connecting, it is read again for a short while. One that is checked
 * is read again while the page shows.
 */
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

  const checked = load.status === 'ready' && load.data.check !== undefined;
  useEffect(() => {
    if (!checked) return;
    const controller = new AbortController();
    const timer = setInterval(() => {
      if (document.visibilityState !== 'visible') return;
      // What was read stays when a later read fails. A read that a change overtook is dropped.
      void fetchIntegration(name, controller.signal).then(({ data }) => {
        if (!data || controller.signal.aborted) return;
        setNewer((known) =>
          (known?.console?.version ?? 0) > (data.console?.version ?? 0) ? known : data,
        );
      });
    }, CHECK_POLL_MS);
    return () => {
      controller.abort();
      clearInterval(timer);
    };
  }, [name, checked]);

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
