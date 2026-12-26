'use client';

/**
 * @tier 3: factories-scoped. The flow without a drawing: as a list of steps to press on a phone, where the diagram would
 * have to scroll both ways, and as text for screen readers beside the diagram.
 */

import { Button, Icon, List, ListItem, Stack, Text } from '@keelgate/hades';
import type { FactoryTicket } from '@keelgate/shared/api';
import { followers, isStart, type FlowModel, type FlowNode } from '../../_lib/flow-model';
import { ticketName } from '../../_lib/factory-words';
import { KindChip, nodeLabel } from './flow-node';
import { EDGE_COLOR } from './tones';

const STARTS_TITLE = 'What starts it';

/** The starts, then the steps of each lane, with the name of each group. */
function groupsOf({ lanes, nodes }: FlowModel): { title: string; nodes: FlowNode[] }[] {
  return [
    { title: STARTS_TITLE, nodes: nodes.filter(isStart) },
    ...lanes.map((title, i) => ({ title, nodes: nodes.filter((n) => n.lane === i) })),
  ].filter((g) => g.nodes.length > 0);
}

function StepRow({
  model,
  node,
  tickets,
  onSelect,
}: {
  model: FlowModel;
  node: FlowNode;
  tickets: FactoryTicket[];
  onSelect: () => void;
}) {
  const next = followers(model, node.id);
  return (
    <Button
      variant="ghost"
      size="tile"
      shape="square"
      fullWidth
      data-node={node.id}
      aria-label={nodeLabel(model, node, tickets)}
      onClick={onSelect}
    >
      <Stack
        direction="horizontal"
        align="start"
        gap="cozy"
        grow
        minWidth="none"
        paddingInline="comfortable"
        paddingBlock="cozy"
      >
        <KindChip kind={node.kind} size={28} {...(node.origin && { origin: node.origin })} />
        <Stack gap="tight" grow minWidth="none" align="start">
          <Text as="span" size="supporting" mono weight="emphasis" align="start">
            {node.title}
          </Text>
          {node.lines.length > 0 && (
            <Text as="span" size="caption" color="muted" align="start" style={{ lineHeight: 1.4 }}>
              {node.lines.join(', ')}
            </Text>
          )}
          {next.map((f) => (
            <Stack
              key={`${f.id}/${f.back}`}
              direction="horizontal"
              align="center"
              gap="tight"
              style={{ color: f.back ? EDGE_COLOR.back : undefined }}
            >
              <Icon name={f.back ? 'arrow-left' : 'arrow-right'} size="xs" label="" />
              <Text
                as="span"
                size="caption"
                align="start"
                style={{ color: 'inherit', lineHeight: 1.4 }}
              >
                {f.back ? `back to ${f.title}` : f.title}
                {f.note && `: ${f.note}`}
              </Text>
            </Stack>
          ))}
        </Stack>
        {tickets.length > 0 && (
          <Stack direction="horizontal" align="center" gap="tight" shrink>
            <Stack
              style={{ width: 6, height: 6, borderRadius: 3, background: 'var(--color-accent)' }}
            />
            <Text as="span" size="caption" mono>
              {tickets.length === 1 ? ticketName(tickets[0]!) : `${tickets.length} tickets`}
            </Text>
          </Stack>
        )}
        <Icon name="chevron-right" size="sm" color="subtle" label="" />
      </Stack>
    </Button>
  );
}

export interface FlowListProps {
  model: FlowModel;
  atWork: ReadonlyMap<string, FactoryTicket[]>;
  onSelect: (id: string) => void;
}

export function FlowList({ model, atWork, onSelect }: FlowListProps) {
  return (
    <Stack gap="none">
      {groupsOf(model).map((group, i) => (
        <Stack
          key={group.title || i}
          gap="none"
          {...(i > 0 &&
            !group.title && { style: { boxShadow: 'inset 0 1px 0 var(--color-border-subtle)' } })}
        >
          {group.title && (
            <Stack
              paddingInline="comfortable"
              paddingBlock="snug"
              style={{
                background: 'var(--color-background)',
                boxShadow:
                  'inset 0 1px 0 var(--color-border-subtle), inset 0 -1px 0 var(--color-border-subtle)',
              }}
            >
              <Text size="caption" mono color="muted">
                {group.title}
              </Text>
            </Stack>
          )}
          <List separator gap="none" aria-label={group.title || 'Steps'}>
            {group.nodes.map((node) => (
              <ListItem key={node.id}>
                <StepRow
                  model={model}
                  node={node}
                  tickets={atWork.get(node.id) ?? []}
                  onSelect={() => onSelect(node.id)}
                />
              </ListItem>
            ))}
          </List>
        </Stack>
      ))}
    </Stack>
  );
}

/** The same as sentences. It is read and never seen. */
export function FlowText({ model, atWork }: Omit<FlowListProps, 'onSelect'>) {
  return (
    <Stack
      role="region"
      aria-label="The flow as text"
      style={{
        position: 'absolute',
        width: 1,
        height: 1,
        overflow: 'hidden',
        clipPath: 'inset(50%)',
        whiteSpace: 'nowrap',
      }}
    >
      {groupsOf(model).map((group, i) => (
        <Stack key={group.title || i}>
          {group.title && <Text>{group.title}</Text>}
          <List ordered>
            {group.nodes.map((node) => (
              <ListItem key={node.id}>
                <Text as="span">{nodeLabel(model, node, atWork.get(node.id) ?? [])}</Text>
              </ListItem>
            ))}
          </List>
        </Stack>
      ))}
    </Stack>
  );
}
