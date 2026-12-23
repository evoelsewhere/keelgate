'use client';

/** @tier 3 — triggers-scoped. "Try it": what a router would choose for a recent
 * delivery or a typed text. Nothing is started. */

import { useEffect, useState } from 'react';
import {
  Alert,
  Button,
  Card,
  CardContent,
  FormField,
  NativeSelect,
  SectionLabel,
  SegmentedControl,
  Stack,
  Text,
  Textarea,
} from '@keelgate/hades';
import { useIsDesktop } from '@keelgate/components';
import type { TriggerKind, TriggerRouting } from '@keelgate/shared/api';
import { listDeliveryPage, previewRouting } from '../_services/triggers-api';
import { toDeliveryRoutingRow } from '../_types';
import type { DeliveryRoutingRow } from '../_types';
import { DeliveryRouting } from './delivery-routing';
import type { RoutingAgentName } from './delivery-routing';

const RECENT = 10;

export interface TryRouterProps {
  kind: TriggerKind;
  promptTemplate: string;
  routing: TriggerRouting;
  agents: RoutingAgentName[];
  /** Offers the recent deliveries of this trigger, or of this source before one exists. */
  triggerId?: string;
  sourceId?: string;
}

interface Recent {
  id: string;
  label: string;
}

type From = 'text' | 'delivery';

/** The recent deliveries a preview can read. Empty until they load, and when there are none. */
function useRecentDeliveries(triggerId?: string, sourceId?: string): Recent[] {
  const [recent, setRecent] = useState<Recent[]>([]);
  useEffect(() => {
    if (triggerId === undefined && sourceId === undefined) return;
    let live = true;
    void listDeliveryPage({ ...(triggerId !== undefined && { triggerId }), limit: 50 }).then(
      (page) => {
        if (!live) return;
        setRecent(
          page.deliveries
            .filter((d) => sourceId === undefined || d.source_id === sourceId)
            .slice(0, RECENT)
            .map((d) => ({
              id: d.id,
              label: `${d.event_type || d.kind}, ${new Date(d.received_at).toLocaleString()}`,
            })),
        );
      },
    );
    return () => {
      live = false;
    };
  }, [triggerId, sourceId]);
  return recent;
}

export function TryRouter({
  kind,
  promptTemplate,
  routing,
  agents,
  triggerId,
  sourceId,
}: TryRouterProps) {
  const isDesktop = useIsDesktop();
  const recent = useRecentDeliveries(triggerId, sourceId);
  const [from, setFrom] = useState<From>('text');
  const [text, setText] = useState('');
  const [deliveryId, setDeliveryId] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [result, setResult] = useState<DeliveryRoutingRow | null>(null);

  const source = recent.length > 0 ? from : 'text';
  const chosenDelivery = deliveryId || (recent[0]?.id ?? '');
  const ready = source === 'text' ? text.trim() !== '' : chosenDelivery !== '';

  async function run() {
    setBusy(true);
    setError(null);
    setResult(null);
    const res = await previewRouting({
      kind,
      prompt_template: promptTemplate,
      routing,
      ...(source === 'text' ? { text } : { delivery_id: chosenDelivery }),
    });
    setBusy(false);
    if (res.error !== null || res.decision === null) {
      setError(res.error ?? 'The router gave no answer.');
      return;
    }
    setResult(toDeliveryRoutingRow(res.decision));
  }

  return (
    <Stack gap="cozy">
      <SectionLabel>Try it</SectionLabel>
      <Text size="caption" color="subtle">
        See what the router would choose. Nothing starts. It costs one model call.
      </Text>
      <Card transparent>
        <CardContent padded compact>
          <Stack gap="cozy">
            {recent.length > 0 && (
              <SegmentedControl
                aria-label="What to try it on"
                value={source}
                onChange={(v) => setFrom(v as From)}
                options={[
                  { value: 'text', label: 'A text' },
                  { value: 'delivery', label: 'A recent delivery' },
                ]}
              />
            )}
            {source === 'text' ? (
              <FormField label="Message" id="try-router-text">
                <Textarea
                  id="try-router-text"
                  rows={3}
                  value={text}
                  onChange={(e) => setText(e.target.value)}
                  placeholder="Please review the change to the sign-in page."
                />
              </FormField>
            ) : (
              <FormField label="Delivery" id="try-router-delivery">
                <NativeSelect
                  id="try-router-delivery"
                  value={chosenDelivery}
                  onChange={(e) => setDeliveryId(e.target.value)}
                >
                  {recent.map((d) => (
                    <option key={d.id} value={d.id}>
                      {d.label}
                    </option>
                  ))}
                </NativeSelect>
              </FormField>
            )}
            <Stack direction="horizontal">
              <Button
                type="button"
                variant="outline"
                size={isDesktop ? 'sm' : 'lg'}
                disabled={busy || !ready}
                onClick={() => void run()}
              >
                {busy ? 'Asking the router…' : 'Try it'}
              </Button>
            </Stack>
          </Stack>
        </CardContent>
      </Card>
      {error !== null && <Alert variant="error">{error}</Alert>}
      {result !== null && (
        <Stack role="status">
          <DeliveryRouting routing={result} runId={null} agents={agents} preview />
        </Stack>
      )}
    </Stack>
  );
}
