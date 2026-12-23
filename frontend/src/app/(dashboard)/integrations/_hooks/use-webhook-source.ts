'use client';

import { useCallback, useEffect, useState } from 'react';
import type { WebhookSource } from '@keelgate/shared/api';
import { fetchWebhookSources } from '../_services/integrations-api';

export const SOURCE_POLL_MS = 5000;
/** Five minutes of polls: time to set up the webhook or verify the address. */
export const SOURCE_POLLS = 60;

/** `source` is null until the integration's source exists, a few seconds after it is saved. */
export type SourceLoad =
  | { status: 'loading' }
  | { status: 'ready'; source: WebhookSource | null }
  | { status: 'error'; code: number };

export type DeliveryState = 'waiting' | 'received' | 'refused';

/** Whether the last delivery was taken or refused. */
export function deliveryState(source: WebhookSource | null): DeliveryState {
  if (!source) return 'waiting';
  const { accepted_count: accepted = 0, last_accepted_at: at, last_rejection_at: no } = source;
  // A source from before the time was recorded has a count only, so the order cannot be told.
  if (no && (accepted === 0 || (at !== undefined && Date.parse(no) > Date.parse(at)))) {
    return 'refused';
  }
  return accepted > 0 ? 'received' : 'waiting';
}

/** The webhook source with the id, read again for a while as long as nothing was accepted last. */
export function useWebhookSource(id: string): { load: SourceLoad; check: () => void } {
  const [load, setLoad] = useState<SourceLoad>({ status: 'loading' });
  const [reads, setReads] = useState(0);
  const [round, setRound] = useState(0);

  const settled =
    load.status === 'ready' ? deliveryState(load.source) === 'received' : load.status === 'error';

  useEffect(() => {
    if (settled || reads >= SOURCE_POLLS) return;
    const controller = new AbortController();
    const timer = setTimeout(
      () => {
        void fetchWebhookSources(controller.signal).then((result) => {
          if (controller.signal.aborted) return;
          setReads((n) => n + 1);
          if (result.data) {
            const source = result.data.find((s) => s.id === id) ?? null;
            setLoad({ status: 'ready', source });
          } else {
            // A failed read after a good one keeps what is shown.
            setLoad((last) =>
              last.status === 'ready' ? last : { status: 'error', code: result.error.status },
            );
          }
        });
      },
      reads === 0 ? 0 : SOURCE_POLL_MS,
    );
    return () => {
      clearTimeout(timer);
      controller.abort();
    };
  }, [id, reads, round, settled]);

  const check = useCallback(() => {
    setLoad({ status: 'loading' });
    setReads(0);
    setRound((n) => n + 1);
  }, []);

  return { load, check };
}
