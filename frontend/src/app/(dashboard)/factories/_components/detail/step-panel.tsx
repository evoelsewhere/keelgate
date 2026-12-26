'use client';

/** @tier 3: factories-scoped. What is known of the chosen step: what starts it, who works there, what follows and how it did. */

import type { ReactNode } from 'react';
import Link from 'next/link';
import { Code, Grid, SectionLabel, Stack, Text } from '@keelgate/hades';
import { useNow } from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { fmtUsd } from '@keelgate/utils';
import type { FactoryActivity, FactoryTicket } from '@keelgate/shared/api';
import { followers, isStart, type FlowModel, type FlowNode } from '../../_lib/flow-model';
import { medianWords, orMore, placeWords, ticketName } from '../../_lib/factory-words';
import { triggerWords } from '../../_lib/trigger-words';
import { EDGE_COLOR, KIND_LOOK } from './tones';

function Part({ title, children }: { title: string; children: ReactNode }) {
  return (
    <Stack gap="snug" role="group" aria-label={title}>
      <SectionLabel>{title}</SectionLabel>
      {children}
    </Stack>
  );
}

/** A label and its value on one line. */
function Line({ label, children }: { label: ReactNode; children: ReactNode }) {
  return (
    <Stack direction="horizontal" justify="between" align="baseline" gap="cozy" minWidth="none">
      <Text as="span" size="supporting" color="muted">
        {label}
      </Text>
      <Text as="span" size="supporting" align="end" style={{ overflowWrap: 'anywhere' }}>
        {children}
      </Text>
    </Stack>
  );
}

/** Each thing that starts the step once, with the triggers that wait for it. */
function Starts({ node }: { node: FlowNode }) {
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
      <Stack gap="cozy">
        {[...groups.values()].map((g) => (
          <Stack key={`${g.text}${g.value}`} gap="tight" minWidth="none">
            <Text size="supporting" style={{ overflowWrap: 'anywhere' }}>
              {g.text}
              {g.value && (
                <>
                  {' '}
                  <Code>{g.value}</Code>
                </>
              )}
            </Text>
            {g.triggers.map((t) => (
              <Text key={t.name} size="caption" color="muted" style={{ overflowWrap: 'anywhere' }}>
                {t.trigger ? (
                  <Text as="span" size="caption" color="accent">
                    <Link href={APP_ROUTES.trigger(t.trigger.id)}>{t.name}</Link>
                  </Text>
                ) : (
                  t.name
                )}
                {t.trigger &&
                  !t.trigger.enabled &&
                  (t.trigger.autoPausedAt ? ', paused after failures' : ', off')}
              </Text>
            ))}
          </Stack>
        ))}
      </Stack>
    </Part>
  );
}

function Agents({ node }: { node: FlowNode }) {
  return (
    <Part title={node.agents.length === 1 ? 'Agent' : 'Agents'}>
      <Stack gap="snug">
        {node.agents.map(({ name, label, agent }) => (
          <Stack
            key={name}
            direction="horizontal"
            justify="between"
            align="baseline"
            gap="none"
            wrap
            minWidth="none"
            style={{ columnGap: 12 }}
          >
            <Text as="span" size="supporting" style={{ overflowWrap: 'anywhere' }}>
              {agent ? <Link href={APP_ROUTES.agents.detail(agent.slug)}>{label}</Link> : label}
            </Text>
            {agent?.model_id && (
              <Text as="span" size="caption" color="subtle" truncate title={agent.model_id}>
                {agent.model_id.split('/').at(-1)}
              </Text>
            )}
          </Stack>
        ))}
      </Stack>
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
      <Stack gap="snug">
        {next.map((f) => (
          <Line key={`${f.id}/${f.back}`} label={f.note ?? (f.back ? 'Returned' : 'Next')}>
            <Link
              href={`?step=${encodeURIComponent(f.id)}`}
              prefetch={false}
              onClick={(event) => {
                event.preventDefault();
                onSelect(f.id);
              }}
              style={f.back ? { color: EDGE_COLOR.back } : undefined}
            >
              {f.back ? `back to ${f.title}` : f.title}
            </Link>
          </Line>
        ))}
      </Stack>
    </Part>
  );
}

function Figures({ node, activity }: { node: FlowNode; activity: FactoryActivity }) {
  const f = activity.steps.find((s) => s.step === node.id);
  if (!f) return null;
  return (
    <Part title="Last 7 days">
      {f.runs === 0 ? (
        <Text size="supporting" color="muted">
          Nothing ran here.
        </Text>
      ) : (
        <Stack gap="snug">
          <Line label="Runs">{orMore(f.runs, activity.capped)}</Line>
          {f.sent_back !== null && <Line label="Sent back">{f.sent_back}</Line>}
          <Line label="Half take">
            {f.median_ms === null ? 'none ended' : `under ${medianWords(f.median_ms)}`}
          </Line>
          <Line label="Spend">{fmtUsd(f.cost_usd)}</Line>
        </Stack>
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
  /** In a sheet on a phone, which names the step itself. The modal has a header for that, and room for two columns. */
  sheet: boolean;
}

export function StepPanel({ model, node, activity, tickets, onSelect, sheet }: StepPanelProps) {
  const now = useNow();
  const starts = node.triggers.length > 0 || node.agents.length > 0;
  const words = [KIND_LOOK[node.kind].label, node.off && 'turned off'].filter(Boolean).join(', ');
  return (
    <Stack gap="relaxed" minWidth="none">
      <Stack gap="tight">
        {sheet && (
          // The sheet's own button to close stands over its corner.
          <Stack style={{ paddingRight: 48 }}>
            <Text size="lead" weight="heavy" style={{ overflowWrap: 'anywhere' }}>
              {node.title}
            </Text>
          </Stack>
        )}
        <Text size="caption" color="subtle">
          {words}
        </Text>
        {node.description && (
          <Text size="supporting" color="muted">
            {node.description}
          </Text>
        )}
        {node.kind === 'person' && (
          <Text size="caption" color="subtle">
            This happens outside the console, so nothing here says whether it is done.
          </Text>
        )}
      </Stack>
      <Grid cols={sheet || !starts ? 1 : 2} gap="relaxed">
        {starts && (
          <Stack gap="relaxed" minWidth="none">
            {node.triggers.length > 0 && <Starts node={node} />}
            {node.agents.length > 0 && <Agents node={node} />}
          </Stack>
        )}
        <Stack gap="relaxed" minWidth="none">
          <Then model={model} node={node} onSelect={onSelect} />
          {tickets.length > 0 && (
            <Part title="In work here">
              <Stack gap="snug">
                {tickets.map((t) => {
                  const place = placeWords(t, model, now);
                  return (
                    <Line
                      key={t.id}
                      label={
                        <Link href={APP_ROUTES.agents.run(t.run.agent.slug, t.run.id)}>
                          {ticketName(t)}
                        </Link>
                      }
                    >
                      {place.waits ? `waits for a reply, ${place.since}` : place.since}
                    </Line>
                  );
                })}
              </Stack>
            </Part>
          )}
          {activity && !isStart(node) && node.kind !== 'person' && (
            <Figures node={node} activity={activity} />
          )}
        </Stack>
      </Grid>
    </Stack>
  );
}
