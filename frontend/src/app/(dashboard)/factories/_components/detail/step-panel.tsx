'use client';

/** @tier 3: factories-scoped. What is known of the chosen step: what starts it, who works there, what follows and how it did. */

import type { ReactNode } from 'react';
import Link from 'next/link';
import {
  Badge,
  Code,
  Grid,
  Icon,
  MetricStrip,
  SectionLabel,
  Stack,
  StatusDot,
  Text,
  type Metric,
} from '@keelgate/hades';
import { AgentAvatar, useNow } from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { fmtUsd } from '@keelgate/utils';
import type { FactoryActivity, FactoryTicket } from '@keelgate/shared/api';
import { followers, isStart, type FlowModel, type FlowNode } from '../../_lib/flow-model';
import { isMoving, medianWords, orMore, placeWords, ticketName } from '../../_lib/factory-words';
import { triggerWords } from '../../_lib/trigger-words';
import { KindChip } from './flow-node';
import { EDGE_COLOR, KIND_LOOK, tint } from './tones';

function Part({ title, children }: { title: string; children: ReactNode }) {
  return (
    <Stack gap="snug" minWidth="none" role="group" aria-label={title}>
      <SectionLabel>{title}</SectionLabel>
      {children}
    </Stack>
  );
}

/** Rows that belong together on one quiet fill, as the figures are. */
function Rows({
  color = 'var(--color-foreground)',
  children,
}: {
  color?: string;
  children: ReactNode;
}) {
  return (
    <Stack
      gap="none"
      minWidth="none"
      style={{
        borderRadius: 8,
        paddingBlock: 4,
        background: tint(color, color === 'var(--color-accent)' ? 9 : 3),
      }}
    >
      {children}
    </Stack>
  );
}

function Row({ children }: { children: ReactNode }) {
  return (
    <Stack
      direction="horizontal"
      align="center"
      gap="none"
      minWidth="none"
      style={{ padding: '7px 12px', columnGap: 10 }}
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
      <Rows color="var(--color-accent)">
        {tickets.map((t) => {
          const place = placeWords(t, model, now);
          const name = ticketName(t);
          return (
            <Row key={t.id}>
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
      </Rows>
    </Part>
  );
}

/** Each thing that starts the step once, with the triggers that wait for it. */
function Starts({ node, sheet }: { node: FlowNode; sheet: boolean }) {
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
    <Part title="Starts when">
      <Rows>
        {[...groups.values()].map((g) => {
          const quiet = g.triggers.every((t) => t.trigger && !t.trigger.enabled);
          return (
            <Stack
              key={`${g.text}${g.value}`}
              direction="horizontal"
              align="baseline"
              gap="none"
              wrap
              minWidth="none"
              style={{ padding: '7px 12px', columnGap: 16, rowGap: 2 }}
            >
              <Text
                as="span"
                size="supporting"
                {...(quiet && { color: 'muted' as const })}
                style={{ flex: '1 1 250px', minWidth: 0, overflowWrap: 'anywhere' }}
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
                gap="tight"
                align={sheet ? 'start' : 'end'}
                minWidth="none"
                style={{ maxWidth: '100%' }}
              >
                {g.triggers.map((t) => (
                  <Stack
                    key={t.name}
                    direction="horizontal"
                    align="center"
                    gap="snug"
                    minWidth="none"
                  >
                    {t.trigger && !t.trigger.enabled && (
                      <Badge variant="dim" size="sm">
                        {t.trigger.autoPausedAt ? 'Paused after failures' : 'Off'}
                      </Badge>
                    )}
                    <Text
                      as="span"
                      size="caption"
                      color={t.trigger ? 'accent' : 'muted'}
                      style={{ overflowWrap: 'anywhere' }}
                    >
                      {t.trigger ? (
                        <Link href={APP_ROUTES.trigger(t.trigger.id)}>{t.name}</Link>
                      ) : (
                        t.name
                      )}
                    </Text>
                  </Stack>
                ))}
              </Stack>
            </Stack>
          );
        })}
      </Rows>
    </Part>
  );
}

function Agents({ node }: { node: FlowNode }) {
  return (
    <Part title={node.agents.length === 1 ? 'Agent' : 'Agents'}>
      <Rows>
        {node.agents.map(({ name, label, agent }) => (
          <Row key={name}>
            <AgentAvatar slug={agent?.slug ?? name} size={28} />
            <Stack gap="none" minWidth="none">
              <Text
                as="span"
                size="supporting"
                weight="emphasis"
                style={{ overflowWrap: 'anywhere' }}
              >
                {agent ? <Link href={APP_ROUTES.agents.detail(agent.slug)}>{label}</Link> : label}
              </Text>
              {agent?.model_id && (
                <Text as="span" size="caption" color="subtle" truncate title={agent.model_id}>
                  {agent.model_id.split('/').at(-1)}
                </Text>
              )}
            </Stack>
          </Row>
        ))}
      </Rows>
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
    <Part title={isStart(node) ? 'Leads to' : 'Then'}>
      <Rows>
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
                  <Text
                    as="span"
                    size="caption"
                    color="subtle"
                    style={{ overflowWrap: 'anywhere' }}
                  >
                    {f.note}
                  </Text>
                )}
              </Stack>
            </Row>
          );
        })}
      </Rows>
    </Part>
  );
}

function Figures({ node, activity }: { node: FlowNode; activity: FactoryActivity }) {
  const f = activity.steps.find((s) => s.step === node.id);
  if (!f) return null;
  const metrics: Metric[] = [
    { id: 'runs', label: 'Runs', value: orMore(f.runs, activity.capped) },
    ...(f.sent_back === null ? [] : [{ id: 'back', label: 'Sent back', value: f.sent_back }]),
    // Half of the runs take less than this.
    f.median_ms === null
      ? { id: 'time', label: 'Half take', value: '–', hint: 'none ended' }
      : { id: 'time', label: 'Half take under', value: medianWords(f.median_ms) },
    { id: 'spend', label: 'Spend', value: fmtUsd(f.cost_usd) },
  ];
  return (
    <Part title="Last 7 days">
      {f.runs === 0 ? (
        <Text size="supporting" color="muted">
          Nothing ran here.
        </Text>
      ) : (
        <MetricStrip aria-label="Figures of the last 7 days" metrics={metrics} />
      )}
      {activity.others_hidden && (
        <Text size="caption" color="subtle">
          These are the runs you may see. Others are hidden.
        </Text>
      )}
    </Part>
  );
}

export interface StepPanelProps {
  model: FlowModel;
  node: FlowNode;
  activity: FactoryActivity | null;
  /** The tickets in work here. */
  tickets: FactoryTicket[];
  onSelect: (id: string) => void;
  /** In a sheet on a phone, which has one column and names the step here. The modal's header does that. */
  sheet: boolean;
}

export function StepPanel({ model, node, activity, tickets, onSelect, sheet }: StepPanelProps) {
  const leads = followers(model, node.id).length > 0;
  return (
    <Stack gap="relaxed" minWidth="none">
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
      {node.triggers.length > 0 && <Starts node={node} sheet={sheet} />}
      {(node.agents.length > 0 || leads) && (
        <Grid cols={!sheet && node.agents.length > 0 && leads ? 2 : 1} gap="comfortable">
          {node.agents.length > 0 && <Agents node={node} />}
          <Then model={model} node={node} onSelect={onSelect} />
        </Grid>
      )}
    </Stack>
  );
}
