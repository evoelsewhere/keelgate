'use client';

/**
 * @tier 3 · triggers-scoped. Waits for the first delivery on a new source and says
 * whether it arrived, was refused and why, or arrived as something no trigger reads.
 */

import { useEffect, useState } from 'react';
import { Callout, Stack, Text } from '@keelgate/hades';
import { getSource, listDeliveryPage } from '../../_services/triggers-api';

const POLL_MS = 3_000;
/** A page left open stops asking after this long. */
const WAIT_MS = 30 * 60_000;

type Seen =
  | { state: 'waiting' }
  | { state: 'refused'; count: number; reason: string }
  | { state: 'unreadable'; reason: string }
  | { state: 'arrived'; eventType: string }
  | { state: 'stopped' };

async function look(sourceId: string): Promise<Seen> {
  const { source } = await getSource(sourceId);
  if ((source?.accepted_count ?? 0) > 0) {
    const { deliveries } = await listDeliveryPage({ sourceId, limit: 1 });
    const latest = deliveries[0];
    // A repeat has a reason too, and is as good a sign.
    if (latest?.reason && latest.redelivery_of === undefined)
      return { state: 'unreadable', reason: latest.reason };
    return { state: 'arrived', eventType: latest?.event_type ?? '' };
  }
  const count = source?.rejection_count ?? 0;
  return count > 0
    ? { state: 'refused', count, reason: source?.last_rejection_reason ?? '' }
    : { state: 'waiting' };
}

/** What a refusal asks the person to look at. */
function refusalHint(reason: string): string {
  if (reason === 'invalid signature')
    return 'The address is right, but the secret is not. Check where you pasted it.';
  return `The address is right. The reason: ${reason || 'none was recorded'}.`;
}

export function FirstDelivery({ sourceId, sender }: { sourceId: string; sender: string }) {
  const [seen, setSeen] = useState<Seen>({ state: 'waiting' });

  useEffect(() => {
    let timer: ReturnType<typeof setTimeout>;
    let live = true;
    const until = Date.now() + WAIT_MS;
    const poll = async () => {
      const next = await look(sourceId);
      if (!live) return;
      if (next.state !== 'arrived' && Date.now() > until) {
        setSeen({ state: 'stopped' });
        return;
      }
      setSeen(next);
      // A refused or unreadable one is being corrected, so the next may be right.
      if (next.state !== 'arrived') timer = setTimeout(() => void poll(), POLL_MS);
    };
    void poll();
    return () => {
      live = false;
      clearTimeout(timer);
    };
  }, [sourceId]);

  return (
    <Stack aria-live="polite" gap="snug">
      {seen.state === 'waiting' && (
        <Callout variant="info">
          <Text size="caption">Waiting for the first delivery from {sender}.</Text>
        </Callout>
      )}
      {seen.state === 'refused' && (
        <Callout variant="warning">
          <Text size="caption">
            {seen.count === 1 ? 'A delivery was' : `${seen.count} deliveries were`} refused.{' '}
            {refusalHint(seen.reason)}
          </Text>
        </Callout>
      )}
      {seen.state === 'unreadable' && (
        <Callout variant="warning">
          <Text size="caption">
            A delivery arrived, but no trigger can read it: {seen.reason}. Check the payload.
          </Text>
        </Callout>
      )}
      {seen.state === 'arrived' && (
        <Callout variant="success">
          <Text size="caption">
            The first delivery from {sender} arrived
            {seen.eventType === '' ? '' : `: ${seen.eventType}`}. The source works.
          </Text>
        </Callout>
      )}
      {seen.state === 'stopped' && (
        <Text size="caption" color="subtle">
          Nothing arrived for half an hour. The Deliveries tab shows it when it does.
        </Text>
      )}
    </Stack>
  );
}
