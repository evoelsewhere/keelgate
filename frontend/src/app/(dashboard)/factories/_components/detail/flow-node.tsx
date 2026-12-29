'use client';

/** @tier 3: factories-scoped. One node of a factory's diagram: a button with its icon, name, lines and tickets. */

import { Button, Icon, Stack, StatusDot, Text } from '@keelgate/hades';
import type { FactoryTicket } from '@keelgate/shared/api';
import { LINE_SIZE, NODE_INSET, TITLE_SIZE, type PlacedNode } from '../../_lib/flow-layout';
import { followers, type FlowModel, type FlowNode } from '../../_lib/flow-model';
import { isMoving, ticketName, ticketRef } from '../../_lib/factory-words';
import { byTheme, fillOf, KIND_LOOK, runAlong, tint } from './tones';

/** As long as a badge stays readable at the corner of a node. */
const REF_MAX = 12;

/** The square with the icon of a kind, or with the logo of the platform that a trigger comes from. */
export function KindChip({
  kind,
  origin,
  size = 24,
}: {
  kind: FlowNode['kind'];
  origin?: FlowNode['origin'];
  size?: number;
}) {
  const look = KIND_LOOK[kind];
  const logo = origin && origin.icon !== 'clock';
  const color = logo ? 'var(--color-foreground)' : look.color;
  return (
    <Stack
      aria-hidden
      align="center"
      justify="center"
      shrink
      {...(origin && { 'data-origin': origin.icon })}
      style={{
        width: size,
        height: size,
        borderRadius: 7,
        // A pale square would look grey on a light ground, so it is filled there.
        color: byTheme('var(--color-background)', color),
        background: byTheme(color, tint(color, 16)),
      }}
    >
      <Icon name={origin?.icon ?? look.icon} size={size < 20 || logo ? 'xs' : '2xs'} label="" />
    </Stack>
  );
}

/** The tickets at work in a step: their numbers, or how many when there are more than two. */
function TicketBadge({ tickets, dimmed }: { tickets: FactoryTicket[]; dimmed: boolean }) {
  const refs = tickets.map(ticketRef);
  const short = refs.every((r) => r !== null && r.length <= REF_MAX);
  const text =
    tickets.length <= 2 && short
      ? refs.join(', ')
      : `${tickets.length} ${tickets.length === 1 ? 'ticket' : 'tickets'}`;
  return (
    <Stack
      aria-hidden
      direction="horizontal"
      align="center"
      gap="none"
      style={{
        position: 'absolute',
        top: -11,
        // On the left, since lines from above come in on the right.
        left: -6,
        height: 21,
        gap: 5,
        paddingInline: 8,
        borderRadius: 11,
        border: `1px solid ${tint('var(--color-accent)', dimmed ? 40 : 100)}`,
        background: tint('var(--color-accent)', dimmed ? 4 : 16, 'var(--color-background)'),
        pointerEvents: 'none',
      }}
    >
      <StatusDot status="accent" size="sm" pulse={tickets.some(isMoving)} />
      <Text as="span" mono style={{ fontSize: 12, lineHeight: 1, whiteSpace: 'nowrap' }}>
        {text}
      </Text>
    </Stack>
  );
}

/** A light that goes around a step while an agent works there. */
function WorkLight({ w, h }: { w: number; h: number }) {
  return (
    <svg
      aria-hidden
      data-at-work
      width={w}
      height={h}
      style={{
        position: 'absolute',
        left: -1,
        top: -1,
        overflow: 'visible',
        pointerEvents: 'none',
      }}
    >
      <rect
        x="1"
        y="1"
        width={w - 2}
        height={h - 2}
        rx="9"
        fill="none"
        stroke="var(--color-accent)"
        strokeWidth="2"
        strokeLinecap="round"
        pathLength={100}
        strokeDasharray="22 78"
        style={runAlong(0, 3.6)}
      />
    </svg>
  );
}

/** What a node says to who cannot see the lines. */
export function nodeLabel(model: FlowModel, node: FlowNode, tickets: FactoryTicket[]): string {
  const then = followers(model, node.id).map(
    (f) => `${f.back ? 'back to' : 'then'} ${f.title}${f.note ? ` (${f.note})` : ''}`,
  );
  return [
    `${node.title}: ${KIND_LOOK[node.kind].label.toLowerCase()}`,
    node.origin && `from ${node.origin.name}`,
    node.agents.map((a) => a.label).join(' and '),
    node.off && 'turned off',
    tickets.length > 0 && `at work on ${tickets.map(ticketName).join(', ')}`,
    then.join(', '),
  ]
    .filter(Boolean)
    .join('. ');
}

export function FlowNodeButton({
  node,
  placed,
  label,
  tickets,
  selected,
  dimmed,
  onSelect,
}: {
  node: FlowNode;
  placed: PlacedNode;
  label: string;
  tickets: FactoryTicket[];
  selected: boolean;
  /** Another ticket's way is shown, and it did not come here. */
  dimmed: boolean;
  onSelect: () => void;
}) {
  const { color } = KIND_LOOK[node.kind];
  const quiet = node.off;
  return (
    <Button
      variant="ghost"
      size="tile"
      data-node={node.id}
      aria-label={label}
      aria-pressed={selected}
      onClick={onSelect}
      style={{
        position: 'absolute',
        left: placed.x,
        top: placed.y,
        width: placed.w,
        height: placed.h,
        borderRadius: 10,
        border: `${selected ? 2 : 1}px ${quiet ? 'dashed' : 'solid'} ${tint(color, selected ? 100 : dimmed ? 30 : 58)}`,
        // A dimmed step loses its colour and not its contrast: its words stay readable.
        background: dimmed ? 'var(--color-surface)' : fillOf(color),
        ...(selected && { outline: `3px solid ${tint(color, 28)}`, outlineOffset: 2 }),
        transition: 'background-color 150ms, border-color 150ms',
      }}
    >
      <Stack
        direction="horizontal"
        align="center"
        gap="none"
        height="full"
        minWidth="none"
        style={{ width: '100%', paddingLeft: 10 - (selected ? 1 : 0) }}
      >
        <Stack style={{ opacity: dimmed ? 0.4 : 1 }}>
          <KindChip kind={node.kind} {...(node.origin && { origin: node.origin })} />
        </Stack>
        <Stack
          gap="none"
          align="start"
          minWidth="none"
          style={{ marginLeft: NODE_INSET.left - 34 }}
        >
          {placed.title.map((text, i) => (
            <Text
              key={i}
              as="span"
              mono
              weight={dimmed ? 'regular' : 'heavy'}
              {...((quiet || dimmed) && { color: 'muted' as const })}
              style={{ fontSize: TITLE_SIZE, lineHeight: '18px', whiteSpace: 'pre' }}
            >
              {text}
            </Text>
          ))}
          {placed.lines.map((text) => (
            <Text
              key={text}
              as="span"
              mono
              color="muted"
              truncate
              style={{
                fontSize: LINE_SIZE,
                lineHeight: '16px',
                maxWidth: placed.w - NODE_INSET.left - 6,
              }}
            >
              {text}
            </Text>
          ))}
        </Stack>
      </Stack>
      {tickets.some(isMoving) && <WorkLight w={placed.w} h={placed.h} />}
      {tickets.length > 0 && <TicketBadge tickets={tickets} dimmed={dimmed} />}
    </Button>
  );
}
