'use client';

/** @tier 3 — triggers-scoped. A small picture of where an event goes: the event,
 * the router that reads it, and the agents it can reach. */

import { Icon, IconTile, Stack, Text } from '@keelgate/hades';
import type { IconName } from '@keelgate/hades';
import { AgentAvatar, useIsDesktop } from '@keelgate/components';

/** More agents than this are counted, not drawn. */
const DRAWN = 4;

function Node({ icon, title, note }: { icon: IconName; title: string; note: string }) {
  return (
    <Stack direction="horizontal" align="center" gap="snug" minWidth="none">
      <IconTile tone="muted">
        <Icon name={icon} size="xs" label="" />
      </IconTile>
      <Stack gap="none" minWidth="none">
        <Text size="caption" weight="emphasis" truncate>
          {title}
        </Text>
        <Text size="micro" color="subtle" truncate>
          {note}
        </Text>
      </Stack>
    </Stack>
  );
}

/** Points to the next node: along the row, or down once the picture stacks,
 * where the padding makes it as wide as the tiles it stands between. */
function Arrow({ wide }: { wide: boolean }) {
  if (wide) return <Icon name="chevron-right" size="2xs" color="subtle" label="leads to" />;
  return (
    <Stack paddingInline="snug">
      <Icon name="chevron-down" size="sm" color="subtle" label="leads to" />
    </Stack>
  );
}

export interface RouteFlowProps {
  /** What fires the trigger, e.g. "Webhook". */
  event: string;
  eventIcon: IconName;
  /** The router, or null when every event goes to one agent. */
  router: { kind: 'decision' | 'chat'; model: string } | null;
  agents: { id: string; slug: string; name?: string }[];
  multiple?: boolean;
}

export function RouteFlow({ event, eventIcon, router, agents, multiple = false }: RouteFlowProps) {
  const wide = useIsDesktop();
  const names = agents.map((a) => a.name?.trim() || a.slug);
  const reach =
    router === null
      ? (names[0] ?? 'No agent chosen')
      : agents.length === 0
        ? 'No candidates yet'
        : multiple
          ? `Up to 3 of ${agents.length}`
          : `One of ${agents.length}`;
  return (
    <Stack
      direction={wide ? 'horizontal' : 'vertical'}
      align={wide ? 'center' : 'start'}
      gap={wide ? 'comfortable' : 'tight'}
      role="group"
      aria-label="Where an event goes"
    >
      <Node icon={eventIcon} title={event} note="Event" />
      <Arrow wide={wide} />
      {router !== null && (
        <>
          <Node
            icon={router.kind === 'chat' ? 'sparkles' : 'route'}
            title={router.model || 'No model chosen'}
            note={router.kind === 'chat' ? 'Language model' : 'Decision model'}
          />
          <Arrow wide={wide} />
        </>
      )}
      <Stack direction="horizontal" align="center" gap="snug" minWidth="none">
        <Stack direction="horizontal" gap="tight" shrink={false}>
          {agents.length === 0 ? (
            <IconTile tone="muted">
              <Icon name="bot" size="xs" label="" />
            </IconTile>
          ) : (
            agents.slice(0, DRAWN).map((a) => <AgentAvatar key={a.id} slug={a.slug} size={24} />)
          )}
        </Stack>
        <Stack gap="none" minWidth="none">
          <Text size="caption" weight="emphasis" truncate>
            {reach}
          </Text>
          <Text size="micro" color="subtle">
            {router === null ? 'Agent' : 'Candidates'}
          </Text>
        </Stack>
      </Stack>
    </Stack>
  );
}
