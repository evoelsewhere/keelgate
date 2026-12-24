'use client';

/** @tier 3 — triggers-scoped. The Target of a routed trigger in its modal: the
 * candidate agents keelgate chooses between, and the settings it routes by. */

import Link from 'next/link';
import { Icon, IconTile, Stack, Text } from '@keelgate/hades';
import { AgentAvatar } from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { useBrand } from '@keelgate/theme/brand-provider';
import type { TriggerRoutingRow } from '../_types';
import type { RoutingAgentName } from './delivery-routing';
import { PlainRow } from './plain-row';
import { PRESET_LABEL } from './routing-words';

/** One line on how a routed trigger decides, for the modal and the list. */
export function routingSummary(routing: TriggerRoutingRow): string {
  const joins = routing.multiple
    ? 'up to 3 agents'
    : routing.joinRuns
      ? 'joins open runs'
      : 'never joins runs';
  return `${routing.model}, ${PRESET_LABEL[routing.confidence]}, ${joins}`;
}

export function RoutedTarget({
  routing,
  agents,
  limits,
}: {
  routing: TriggerRoutingRow;
  agents: RoutingAgentName[];
  /** The parallel and overflow line shown beside the first candidate, where nothing else says it. */
  limits?: string;
}) {
  const { productName } = useBrand();
  const fallbackName = (id: string) => {
    const a = agents.find((x) => x.id === id);
    return a?.name?.trim() || a?.slug || id;
  };
  return (
    <Stack gap="snug">
      <PlainRow
        leading={
          <IconTile tone="accent">
            <Icon name="route" size="xs" label="" />
          </IconTile>
        }
        actions={
          limits === undefined ? undefined : (
            <Text size="micro" color="subtle">
              {limits}
            </Text>
          )
        }
      >
        <Stack gap="none">
          <Text size="supporting" weight="emphasis">
            A {routing.router === 'chat' ? 'language' : 'decision'} model chooses between{' '}
            {routing.candidates.length} agents
          </Text>
          <Text mono size="micro" color="subtle">
            {routingSummary(routing)}
          </Text>
        </Stack>
      </PlainRow>
      {routing.candidates.map((id) => {
        const a = agents.find((x) => x.id === id);
        const label = a?.name?.trim() || a?.slug || id;
        const row = (
          <PlainRow
            leading={
              a !== undefined ? (
                <AgentAvatar slug={a.slug} size={32} />
              ) : (
                <IconTile tone="muted">
                  <Icon name="bot" size="xs" label="" />
                </IconTile>
              )
            }
            actions={
              routing.fallbackAgentTypeId === id ? (
                <Text size="micro" color="subtle">
                  fallback
                </Text>
              ) : undefined
            }
          >
            <Stack gap="none">
              <Text size="supporting" weight="emphasis">
                {label}
              </Text>
              {a !== undefined && (
                <Text mono size="micro" color="subtle">
                  agt/{a.slug}
                </Text>
              )}
            </Stack>
          </PlainRow>
        );
        // A candidate no longer in the agent list has no page to open.
        return a === undefined ? (
          <Stack key={id}>{row}</Stack>
        ) : (
          <Stack asChild key={id}>
            <Link href={APP_ROUTES.agents.detail(a.slug)} aria-label={`Open agent ${label}`}>
              {row}
            </Link>
          </Stack>
        );
      })}
      <Text size="caption" color="subtle">
        {routing.fallbackAgentTypeId === null
          ? `When ${productName} is unsure, no run starts.`
          : `When ${productName} is unsure, ${fallbackName(routing.fallbackAgentTypeId)} takes the delivery.`}
        {!routing.multiple &&
          ' A message that surely asks for no work, such as a thank you, starts no run.'}
      </Text>
      {routing.joinRuns && routing.joinKey !== '' && (
        <Stack direction="horizontal" align="center" gap="snug" minWidth="none">
          <Text size="caption" color="subtle">
            Join key
          </Text>
          <Text mono size="caption" truncate>
            {routing.joinKey}
          </Text>
        </Stack>
      )}
    </Stack>
  );
}
