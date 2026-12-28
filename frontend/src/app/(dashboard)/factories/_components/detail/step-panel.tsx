'use client';

/** @tier 3: factories-scoped. What is known of the chosen step: what starts it, who works there, what follows and how it did. */

import type { ReactNode } from 'react';
import Link from 'next/link';
import { Button, Code, Icon, SectionLabel, Stack, StatusDot, Text } from '@keelgate/hades';
import { useNow } from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { fmtUsd } from '@keelgate/utils';
import type { FactoryActivity, FactoryTicket } from '@keelgate/shared/api';
import { followers, isStart, type FlowModel, type FlowNode } from '../../_lib/flow-model';
import { isMoving, medianWords, orMore, placeWords, ticketName } from '../../_lib/factory-words';
import { triggerWords } from '../../_lib/trigger-words';
import { KindChip } from './flow-node';
import { StepAgents } from './step-agents';
import { StepTrigger, type StepActions } from './step-triggers';
import { EDGE_COLOR, KIND_LOOK, tint } from './tones';

/** A part of the step, parted from the one above by a hairline. */
function Part({
  title,
  action,
  inline = false,
  children,
}: {
  title: string;
  action?: ReactNode;
  /** Short content stands beside the title. */
  inline?: boolean;
  children: ReactNode;
}) {
  return (
    <Stack
      direction={inline ? 'horizontal' : 'vertical'}
      {...(inline && { align: 'center' as const, wrap: true })}
      gap={inline ? 'relaxed' : 'snug'}
      minWidth="none"
      role="group"
      aria-label={title}
      style={{ borderTop: '1px solid var(--color-border-subtle)', paddingTop: 12 }}
    >
      <Stack direction="horizontal" align="center" justify="between" minWidth="none">
        <SectionLabel>{title}</SectionLabel>
        {action}
      </Stack>
      <Stack
        direction={inline ? 'horizontal' : 'vertical'}
        {...(inline && { wrap: true, grow: true })}
        gap={inline ? 'relaxed' : 'none'}
        minWidth="none"
      >
        {children}
      </Stack>
    </Stack>
  );
}

function Row({ children, inset = 0 }: { children: ReactNode; inset?: number }) {
  return (
    <Stack
      direction="horizontal"
      align="center"
      gap="none"
      minWidth="none"
      style={{ paddingBlock: 6, paddingInline: inset, columnGap: 10 }}
    >
      {children}
    </Stack>
  );
}

/** "Works", and that nothing starts it when that is so. */
export const kindWords = (node: FlowNode) =>
  [KIND_LOOK[node.kind].label, node.off && 'turned off'].filter(Boolean).join(', ');

/** What is at work here now. It moves, and a ticket that waits for a person does not. */
function InWork({ model, tickets }: { model: FlowModel; tickets: FactoryTicket[] }) {
  const now = useNow();
  return (
    <Part title="In work here">
      <Stack
        gap="none"
        minWidth="none"
        style={{ borderRadius: 8, paddingBlock: 4, background: tint('var(--color-accent)', 9) }}
      >
        {tickets.map((t) => {
          const place = placeWords(t, model, now);
          const name = ticketName(t);
          return (
            <Row key={t.id} inset={12}>
              <StatusDot
                status={place.waits ? 'degraded' : 'accent'}
                size="sm"
                pulse={isMoving(t)}
              />
              <Text
                as="span"
                size="supporting"
                weight="emphasis"
                style={{ flexShrink: 0, maxWidth: '50%' }}
              >
                <Link href={APP_ROUTES.agents.run(t.run.agent.slug, t.run.id)}>{name}</Link>
              </Text>
              <Stack grow minWidth="none">
                {t.title !== name && (
                  <Text as="span" size="supporting" color="muted" truncate title={t.title}>
                    {t.title}
                  </Text>
                )}
              </Stack>
              <Text
                as="span"
                size="supporting"
                color="muted"
                tabular
                style={{ whiteSpace: 'nowrap' }}
              >
                {place.waits ? `waits for a reply, ${place.since}` : place.since}
              </Text>
            </Row>
          );
        })}
      </Stack>
    </Part>
  );
}

/** Each thing that starts the step once, with the triggers that wait for it. */
function Starts({
  node,
  sheet,
  actions,
}: {
  node: FlowNode;
  sheet: boolean;
  actions: StepActions;
}) {
  const groups = new Map<
    string,
    { text: string; value?: string; triggers: FlowNode['triggers'] }
  >();
  for (const t of node.triggers) {
    const words = t.trigger
      ? triggerWords(t.trigger)
      : { text: 'You may not see what these wait for' };
    const key = JSON.stringify(words);
    const group = groups.get(key) ?? { ...words, triggers: [] };
    group.triggers.push(t);
    groups.set(key, group);
  }
  return (
    <Part
      title="Starts when"
      action={
        node.triggers.some((t) => t.trigger) && (
          <Button variant="ghost" size="sm" onClick={() => actions.onDeliveries(node.id)}>
            Last deliveries
            <Icon name="chevron-right" size="2xs" />
          </Button>
        )
      }
    >
      {[...groups.values()].map((g) => {
        const quiet = g.triggers.every((t) => t.trigger && !t.trigger.enabled);
        return (
          <Stack
            key={`${g.text}${g.value}`}
            direction="horizontal"
            align="center"
            gap="none"
            wrap
            minWidth="none"
            style={{ paddingBlock: 6, columnGap: 24, rowGap: 4 }}
          >
            <Text
              as="span"
              size="supporting"
              {...(quiet && { color: 'muted' as const })}
              style={{ flex: '1 1 260px', minWidth: 0, overflowWrap: 'anywhere' }}
            >
              {g.text}
              {g.value && (
                <>
                  {' '}
                  {/* Goes to the next line whole, and breaks only when it is longer than one. */}
                  <Code style={{ display: 'inline-block', maxWidth: '100%' }}>{g.value}</Code>
                </>
              )}
            </Text>
            <Stack
              gap={sheet ? 'tight' : 'snug'}
              align="stretch"
              minWidth="none"
              style={{ flex: sheet ? '1 1 100%' : '1 1 300px' }}
            >
              {g.triggers.map((t) => (
                <StepTrigger key={t.name} of={t} sheet={sheet} actions={actions} />
              ))}
            </Stack>
          </Stack>
        );
      })}
    </Part>
  );
}

function Agents({ node }: { node: FlowNode }) {
  return (
    <Part title={node.agents.length === 1 ? 'Agent' : 'Agents'}>
      <StepAgents agents={node.agents} />
    </Part>
  );
}

function Then({
  model,
  node,
  onSelect,
}: {
  model: FlowModel;
  node: FlowNode;
  onSelect: (id: string) => void;
}) {
  const next = followers(model, node.id);
  if (next.length === 0) return null;
  return (
    <Part title={isStart(node) ? 'Leads to' : 'Then'} inline>
      {next.map((f) => {
        const to = model.nodes.find((n) => n.id === f.id);
        return (
          <Row key={`${f.id}/${f.back}`}>
            {/* As wide as an avatar, so the names of both lists stand in line. */}
            <Stack align="center" shrink style={{ width: 28 }}>
              {f.back ? (
                <Stack
                  align="center"
                  justify="center"
                  style={{
                    width: 24,
                    height: 24,
                    borderRadius: 7,
                    color: EDGE_COLOR.back,
                    background: tint(EDGE_COLOR.back, 14),
                  }}
                >
                  <Icon name="arrow-left" size="xs" label="" />
                </Stack>
              ) : (
                to && <KindChip kind={to.kind} />
              )}
            </Stack>
            <Stack gap="none" minWidth="none">
              <Text
                as="span"
                size="supporting"
                weight="emphasis"
                style={{ overflowWrap: 'anywhere' }}
              >
                <Link
                  href={`?step=${encodeURIComponent(f.id)}`}
                  prefetch={false}
                  onClick={(event) => {
                    event.preventDefault();
                    onSelect(f.id);
                  }}
                >
                  {f.back ? `back to ${f.title}` : f.title}
                </Link>
              </Text>
              {f.note && (
                <Text as="span" size="caption" color="subtle" style={{ overflowWrap: 'anywhere' }}>
                  {f.note}
                </Text>
              )}
            </Stack>
          </Row>
        );
      })}
    </Part>
  );
}

/** How the step did, in one line: a figure here is read in passing and takes little room. */
function Figures({ node, activity }: { node: FlowNode; activity: FactoryActivity }) {
  const f = activity.steps.find((s) => s.step === node.id);
  if (!f) return null;
  const facts = [
    `${orMore(f.runs, activity.capped)} ${f.runs === 1 ? 'run' : 'runs'}`,
    ...(f.sent_back === null ? [] : [`${f.sent_back} sent back`]),
    // Half of the runs take less than this.
    f.median_ms === null ? 'none ended' : `half under ${medianWords(f.median_ms)}`,
    `${fmtUsd(f.cost_usd)} spent`,
  ];
  return (
    <Stack gap="tight" minWidth="none" role="group" aria-label="Last 7 days">
      <Text size="supporting" tabular>
        <Text as="span" size="supporting" color="muted">
          Last 7 days:
        </Text>{' '}
        {f.runs === 0 ? 'nothing ran here.' : facts.join(', ')}
      </Text>
      {activity.others_hidden && (
        <Text size="caption" color="subtle">
          These are the runs you may see. Others are hidden.
        </Text>
      )}
    </Stack>
  );
}

/** Whether the step has an agent to tell of, which needs the wide dialog. */
export const isWide = (node: FlowNode) => node.agents.length > 0;

export interface StepPanelProps {
  model: FlowModel;
  node: FlowNode;
  activity: FactoryActivity | null;
  /** The tickets in work here. */
  tickets: FactoryTicket[];
  onSelect: (id: string) => void;
  actions: StepActions;
  /** In a sheet on a phone, which has one column and names the step here. The modal's header does that. */
  sheet: boolean;
}

export function StepPanel({
  model,
  node,
  activity,
  tickets,
  onSelect,
  actions,
  sheet,
}: StepPanelProps) {
  return (
    <Stack gap="cozy" minWidth="none">
      {sheet && (
        <Stack gap="snug">
          {/* The sheet's own button to close stands over its corner. */}
          <Stack direction="horizontal" align="center" gap="cozy" style={{ paddingRight: 48 }}>
            <KindChip kind={node.kind} size={32} {...(node.origin && { origin: node.origin })} />
            <Stack gap="none" minWidth="none">
              <Text size="lead" weight="heavy" style={{ overflowWrap: 'anywhere' }}>
                {node.title}
              </Text>
              <Text size="caption" color="subtle">
                {kindWords(node)}
              </Text>
            </Stack>
          </Stack>
          {node.description && (
            <Text size="supporting" color="muted">
              {node.description}
            </Text>
          )}
        </Stack>
      )}
      {node.kind === 'person' && (
        <Text size="caption" color="subtle">
          This happens outside the console, so nothing here says whether it is done.
        </Text>
      )}
      {tickets.length > 0 && <InWork model={model} tickets={tickets} />}
      {activity && !isStart(node) && node.kind !== 'person' && (
        <Figures node={node} activity={activity} />
      )}
      {node.triggers.length > 0 && <Starts node={node} sheet={sheet} actions={actions} />}
      {node.agents.length > 0 && <Agents node={node} />}
      <Then model={model} node={node} onSelect={onSelect} />
    </Stack>
  );
}
