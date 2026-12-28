'use client';

/**
 * @tier 3 — triggers-owned, with two feature-area consumers: the Triggers page
 * and the agent detail page (`agents/[slug]/_components/agent-triggers-tab.tsx`).
 * Stays Tier 3 deliberately: the panel speaks in delivery outcomes and replay
 * semantics, Triggers vocabulary that does not belong in `src/components/`.
 *
 * One delivery's payload and outcome in a modal, shared by the platform
 * Deliveries tab and the agent page so the two surfaces cannot drift.
 */

import {
  Anchor,
  FactList,
  Modal,
  ModalBody,
  ModalColumns,
  ModalHeader,
  Separator,
  Stack,
  StatusDot,
  Text,
  type Fact,
} from '@keelgate/hades';
import { APP_ROUTES } from '@keelgate/lib/routing';
import Link from 'next/link';
import {
  DeliveryFailure,
  DeliveryPayload,
  DeliveryRoutings,
  RedeliverButton,
  RedeliverNotices,
  deliveryOutcome,
  hasPayload,
  useRedeliver,
} from './delivery-detail';
import type { RedeliverAction } from './delivery-detail';
import {
  deliveryDotStatus,
  deliveryDuration,
  coalesceKeyText,
  coalesceKeysFor,
  deliveryTriggerLabel,
  shortId,
  formatTimestampUtc,
  supersededRuns,
} from '../_types';
import type { DeliveryRow, TriggerRow } from '../_types';
import { useHasScope } from '../../_components/permissions-provider';
import type { RoutingAgentName } from './delivery-routing';
import { DeliveryFrom } from './delivery-from';
import { deliveryResult, deliverySourceTitle, deliveryStatusLabel } from '../_types/delivery-words';

/**
 * Where a run id links to for a delivery owned by `owner`.
 *
 * Only a trigger that runs one agent has a run page to name from its own slug. A
 * routed trigger picks its agent per run, so its run ids stay plain text, as in
 * the trigger modal's delivery table.
 */
export function runHrefFor(owner: TriggerRow | undefined): ((runId: string) => string) | undefined {
  if (owner === undefined || owner.routing !== null || owner.agentSlug === '') return undefined;
  const slug = owner.agentSlug;
  return (runId) => APP_ROUTES.agents.run(slug, runId);
}

export interface DeliveryDetailPanelProps {
  delivery: DeliveryRow;
  onClose: () => void;
  /** Replays the delivery. */
  onRedeliver?: RedeliverAction;
  /** False when the caller lacks run authority on the trigger's agent. */
  redeliverAllowed?: boolean;
  /** The caller may write the delivery's trigger, though not every one. */
  mayWriteTrigger?: boolean;
  /**
   * Jumps to the owning trigger's configuration. Offered only when the caller
   * has somewhere to jump to: the platform page opens the trigger's detail modal, the agent
   * page navigates to Triggers.
   */
  onOpenTrigger?: (triggerId: string) => void;
  /** Names the agents a routing decision mentions. */
  agents?: RoutingAgentName[];
  /** Where the run id links to. Without it the id is plain text. */
  runHref?: (runId: string) => string;
  /** Names the source in the title, "pull_request from <source>". */
  sourceName?: (id: string) => string;
}

/**
 * The row was clicked to ask what this arrival did, not to configure anything,
 * so the panel carries no trigger settings: status, timestamp, the detail body, and at most
 * a pointer to the trigger that owns it.
 */
export function DeliveryDetailPanel({
  delivery,
  onClose,
  onRedeliver,
  redeliverAllowed = true,
  mayWriteTrigger = false,
  onOpenTrigger,
  agents,
  runHref,
  sourceName,
}: DeliveryDetailPanelProps) {
  const canWrite = useHasScope('triggers:write');
  // Read once into a const so the narrowing survives into the click handler.
  const triggerId = delivery.triggerId;
  // The delivery's own coalescing facts, in the same rows as the rest. A delivery
  // that matched several coalescing triggers names each row's trigger.
  const coalesceKeys = coalesceKeysFor(delivery);
  const superseded = supersededRuns(delivery);
  const coalescingTriggers = new Set([
    ...coalesceKeys.map((c) => c.triggerId),
    ...superseded.map((r) => r.triggerId),
  ]);
  const forTrigger = (label: string, id: string) =>
    coalescingTriggers.size < 2
      ? label
      : `${label} (${delivery.runs.find((r) => r.triggerId === id)?.triggerName ?? id})`;
  // The link opens `triggerId`, so it is named from that trigger. The generic
  // label can read `first-trigger +1` for a delivery that fanned out, which would
  // name a different trigger than the one the click opens.
  const linkedName =
    triggerId === null
      ? null
      : (delivery.triggerName ??
        delivery.runs.find((r) => r.triggerId === triggerId)?.triggerName ??
        shortId(triggerId));
  // What the delivery did, read for the whole delivery since the modal is not
  // scoped to one trigger.
  const outcome = deliveryOutcome(delivery);
  // A replay for every trigger that takes the event is for who may write them all.
  const redeliverForIt: RedeliverAction | undefined =
    onRedeliver && ((d, id) => onRedeliver(d, id ?? d.triggerId ?? undefined));
  const redeliver = useRedeliver(delivery, canWrite ? onRedeliver : redeliverForIt);
  const canRedeliver = onRedeliver !== undefined && outcome.redeliverable;
  const statusLabel = deliveryStatusLabel(delivery.status);
  const via =
    delivery.kind === 'scheduled'
      ? 'Schedule'
      : delivery.kind === 'manual'
        ? 'Manual fire'
        : delivery.kind === 'event'
          ? 'Platform event'
          : 'Webhook';
  const failed = (outcome.error ?? '') !== '' || (outcome.note ?? '') !== '';

  const facts: Fact[] = [
    {
      label: 'Trigger',
      // The name is the way to the trigger, where the caller has somewhere to go.
      value:
        triggerId !== null && onOpenTrigger !== undefined ? (
          <Anchor
            href={APP_ROUTES.trigger(triggerId)}
            onClick={(e) => {
              // The caller opens the trigger in place; the address still names it.
              e.preventDefault();
              onOpenTrigger(triggerId);
            }}
          >
            {linkedName}
          </Anchor>
        ) : (
          deliveryTriggerLabel(delivery)
        ),
    },
    { label: 'Arrived via', value: via },
    ...(delivery.sender === null
      ? []
      : [{ label: 'From', value: <DeliveryFrom delivery={delivery} /> }]),
    { label: 'Received', value: formatTimestampUtc(delivery.receivedAt) },
    { label: 'Dispatch time', value: deliveryDuration(delivery) },
    {
      // The run this delivery started, linked when there is a page for it.
      label: 'Run',
      mono: delivery.runId !== null,
      value:
        delivery.runId === null ? (
          'No run started'
        ) : runHref === undefined ? (
          delivery.runId
        ) : (
          <Anchor asChild>
            <Link href={runHref(delivery.runId)}>{delivery.runId}</Link>
          </Anchor>
        ),
    },
    ...coalesceKeys.map((c) => ({
      label: forTrigger('Coalescing key', c.triggerId),
      mono: !c.keyTooLong,
      value: coalesceKeyText(c),
    })),
    ...superseded.map((r) => ({
      label: forTrigger('Replaced by', r.triggerId),
      mono: true,
      value: r.supersededBy,
    })),
  ];
  const hasMore = outcome.routed.length > 0 || hasPayload(delivery) || canRedeliver;

  return (
    <Modal open onClose={onClose} size={hasMore ? 'wide' : 'xl'}>
      <ModalHeader
        title={deliverySourceTitle(delivery, sourceName)}
        description={`Delivery ${delivery.id}`}
      />
      <ModalBody flush gapless constrained>
        {/* The status and why, first: it is what the delivery was opened to ask. */}
        <Stack paddingInline="comfortable" paddingBlock="cozy" gap="snug">
          <Stack direction="horizontal" align="center" gap="snug">
            <StatusDot status={deliveryDotStatus(delivery.status)} size="sm" aria-hidden />
            <Text as="span" size="supporting" weight="emphasis">
              {statusLabel}
            </Text>
            {!failed && delivery.runId === null && (
              <Text as="span" size="supporting" color="muted">
                {deliveryResult(delivery).text}
              </Text>
            )}
          </Stack>
          {failed && <DeliveryFailure error={outcome.error} note={outcome.note} />}
          <RedeliverNotices redeliver={redeliver} />
        </Stack>
        <Separator />

        {/* The routing decision and the payload stand beside the facts. With nothing to say they
            are left out, so no empty column stays. */}
        <Stack padding="comfortable">
          {hasMore ? (
            <ModalColumns>
              <FactList facts={facts} />
              <Stack gap="cozy">
                <DeliveryRoutings routed={outcome.routed} agents={agents} />
                <DeliveryPayload
                  delivery={delivery}
                  heading={
                    <Text size="caption" color="muted">
                      Request payload
                    </Text>
                  }
                />
                {canRedeliver && (
                  <Stack direction="horizontal" justify="end">
                    <RedeliverButton
                      redeliver={redeliver}
                      allowed={(canWrite || mayWriteTrigger) && redeliverAllowed}
                    />
                  </Stack>
                )}
              </Stack>
            </ModalColumns>
          ) : (
            <FactList facts={facts} />
          )}
        </Stack>
      </ModalBody>
    </Modal>
  );
}
