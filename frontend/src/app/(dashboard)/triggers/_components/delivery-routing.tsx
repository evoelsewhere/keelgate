'use client';

/** @tier 3 — triggers-scoped. How keelgate routed one delivery of a "Let keelgate
 * choose" trigger: the agent and run it reached, why, and every score. */

import type * as React from 'react';
import {
  Badge,
  Callout,
  Card,
  CardContent,
  Icon,
  IconTile,
  Progress,
  SectionLabel,
  Stack,
  Text,
} from '@keelgate/hades';
import { AgentAvatar } from '@keelgate/components';
import { StatusChip } from './status-chip';
import { useBrand } from '@keelgate/theme/brand-provider';
import { confidencePresetOf } from '../_types';
import type { DeliveryRoutingRow } from '../_types';
import { RouteCandidates } from './route-candidates';
import { ACCEPTED_LEVELS, breakable, PRESET_LABEL, ROUTER_NAME } from './routing-words';

/** An agent the panel can name; an id it cannot find is shown as the id. */
export interface RoutingAgentName {
  id: string;
  slug: string;
  name?: string;
}

const score = (p: number) => p.toFixed(2);

/** The threshold in words, e.g. "Balanced (0.70)". */
export function thresholdLabel(threshold: number): string {
  const preset = confidencePresetOf(threshold);
  return preset === null ? score(threshold) : `${PRESET_LABEL[preset]} (${score(threshold)})`;
}

/** What the fallback row says: whether the fallback took the delivery, and why. */
export function fallbackText(d: DeliveryRoutingRow): string {
  if (d.outcome === 'no_work') return 'Not used. The message asks for no work.';
  if (d.fallbackReason === 'run_closed')
    return 'Not used. The chosen run closed first, so a new run of its agent started.';
  if (d.error !== null) {
    return d.outcome === 'no_run'
      ? 'Not set. The routing decision failed.'
      : 'Used. The routing decision failed.';
  }
  const best = d.probability ?? d.agentScores[0]?.probability;
  const below =
    d.router === 'chat'
      ? 'The model was not sure enough'
      : best === undefined || d.threshold === null
        ? 'No candidate scored'
        : `Best score ${score(best)} is below ${thresholdLabel(d.threshold)}`;
  if (d.outcome === 'fallback_run') return `Used. ${below}.`;
  if (d.outcome === 'no_run') return `Not set. ${below}.`;
  return 'Not used';
}

function Row({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <Stack direction={{ base: 'vertical', md: 'horizontal' }} align="start" gap="tight">
      <Stack shrink={false} minWidth={{ md: 'form-field-sm' }} maxWidth="form-field-sm">
        <Text size="caption" color="muted">
          {label}
        </Text>
      </Stack>
      <Stack grow minWidth="none">
        {children}
      </Stack>
    </Stack>
  );
}

export interface DeliveryRoutingProps {
  routing: DeliveryRoutingRow;
  /** The run the delivery started or joined, from its delivery run row. */
  runId: string | null;
  agents: RoutingAgentName[];
  /** A try of the router: nothing was delivered or started. */
  preview?: boolean;
}

export function DeliveryRouting({
  routing: d,
  runId,
  agents,
  preview = false,
}: DeliveryRoutingProps) {
  const { productName } = useBrand();
  const named = (id: string) => {
    const a = agents.find((x) => x.id === id);
    return { name: a?.name?.trim() || a?.slug || id, slug: a?.slug ?? id, known: a !== undefined };
  };
  const noWork = d.outcome === 'no_work';
  const agent =
    noWork || d.outcome === 'no_run' || d.agentTypeId === null ? null : named(d.agentTypeId);
  const fallback = d.outcome === 'fallback_run';
  const unrouted = d.outcome === 'no_run';
  const picks = d.candidates ?? [];
  const chosen = picks.filter((p) => p.chosen);
  const several = chosen.length > 1;
  const confidence =
    !several && !fallback && (agent !== null || noWork) && !d.keyMatched && d.model !== null
      ? d.probability
      : null;
  const headline = () => {
    if (noWork) return 'No work to do';
    if (agent === null) return preview ? 'No run would start' : 'No run started';
    if (several) return `${chosen.length} agents ${preview ? 'would start' : 'chosen'}`;
    return agent.name;
  };
  return (
    <Stack gap="cozy">
      <SectionLabel>{preview ? 'What the router would do' : 'Routing'}</SectionLabel>
      <Card transparent>
        <CardContent padded compact>
          <Stack direction="horizontal" align="center" gap="cozy">
            {/* An agent missing from the list shows as its id, which is not the slug its avatar comes from. */}
            {several || !agent?.known ? (
              <IconTile tone="muted">
                <Icon
                  name={noWork ? 'check-circle' : agent === null ? 'x-circle' : 'route'}
                  size="xs"
                  label=""
                />
              </IconTile>
            ) : (
              <AgentAvatar slug={agent.slug} size={32} />
            )}
            <Stack gap="tight" grow minWidth="none">
              <Stack direction="horizontal" align="center" gap="snug">
                <Text as="span" size="supporting" weight="emphasis">
                  {headline()}
                </Text>
                {fallback && <StatusChip status="degraded">fallback</StatusChip>}
                {d.keyMatched && (
                  <Badge variant="secondary" size="sm">
                    joined by key
                  </Badge>
                )}
              </Stack>
              <Text as="span" size="micro" mono color="subtle">
                {agent !== null
                  ? several
                    ? chosen.map((p) => named(p.agentTypeId).name).join(', ')
                    : agent.slug
                  : noWork
                    ? 'the message asks for no work, so no agent starts'
                    : d.error !== null
                      ? 'the decision failed and no fallback is set'
                      : `${productName} was not sure enough to route`}
              </Text>
            </Stack>
            {confidence !== null && (
              <Stack align="end" gap="tight" shrink={false}>
                <Text as="span" size="supporting" mono weight="emphasis" tabular>
                  {score(confidence)}
                </Text>
                <Text as="span" size="micro" color="subtle">
                  confidence
                </Text>
              </Stack>
            )}
          </Stack>
        </CardContent>
      </Card>

      {d.error !== null && (
        <Callout variant="warning">
          <Stack gap="tight" minWidth="none">
            <Text size="caption" weight="emphasis">
              {unrouted
                ? 'The routing decision failed, and the trigger has no fallback agent, so no run started.'
                : 'The routing decision failed, so the delivery went to the fallback agent.'}
            </Text>
            <Text mono size="micro" color="subtle" preserveWhitespace>
              {breakable(d.error)}
            </Text>
          </Stack>
        </Callout>
      )}

      <Stack gap="snug">
        {d.router !== undefined && (
          <Row label="Router">
            <Text size="caption">{ROUTER_NAME[d.router]}</Text>
          </Row>
        )}
        {!preview && !several && (
          <Row label="Decision">
            {runId === null ? (
              <Text size="caption">No run started</Text>
            ) : (
              <Stack direction="horizontal" align="center" gap="snug">
                <Text size="caption">{d.outcome === 'joined_run' ? 'Joined run' : 'New run'}</Text>
                <Text mono size="caption" color="accent">
                  {runId}
                </Text>
              </Stack>
            )}
          </Row>
        )}
        {!preview && (
          <Row label="Key match">
            <Text size="caption" color={d.joinKey === null ? 'subtle' : undefined}>
              {d.joinKey === null
                ? 'Not set on this trigger'
                : d.keyMatched
                  ? 'Matched an open run'
                  : 'No open run for this key'}
            </Text>
          </Row>
        )}
        <Row label="Fallback">
          <Text size="caption">{fallbackText(d)}</Text>
        </Row>
        <Row label="Model">
          {d.model === null ? (
            <Text size="caption" color="subtle">
              Not called. The key decided the run.
            </Text>
          ) : (
            <Text mono size="caption">
              {d.model}
            </Text>
          )}
        </Row>
      </Stack>

      {picks.length > 0 && !d.keyMatched && (
        <Stack gap="snug">
          <Stack direction="horizontal" align="center" justify="between" gap="snug" wrap>
            <Text size="caption" color="muted">
              Candidates
            </Text>
            <Text size="micro" color="subtle">
              {d.threshold !== null
                ? `Routes at ${thresholdLabel(d.threshold)} or above`
                : d.preset !== undefined &&
                  `${PRESET_LABEL[d.preset]} accepts ${ACCEPTED_LEVELS[d.preset]}`}
            </Text>
          </Stack>
          <RouteCandidates
            picks={picks}
            nameOf={(id) => named(id).name}
            preview={preview}
            showRuns={several}
          />
        </Stack>
      )}

      {picks.length === 0 && d.agentScores.length > 0 && (
        <Stack gap="snug">
          <Stack direction="horizontal" align="center" justify="between">
            <Text size="caption" color="muted">
              Scores
            </Text>
            {d.threshold !== null && (
              <Text size="micro" color="subtle">
                Routes at {thresholdLabel(d.threshold)} or above
              </Text>
            )}
          </Stack>
          {d.agentScores.map((s, i) => {
            const label = named(s.agentTypeId).name;
            return (
              <Stack key={s.agentTypeId} direction="horizontal" align="center" gap="cozy">
                <Stack shrink={false} minWidth={{ md: 'form-field-sm' }} maxWidth="form-field-sm">
                  <Text
                    size="caption"
                    weight={i === 0 ? 'emphasis' : undefined}
                    color={i === 0 ? undefined : 'muted'}
                    truncate
                  >
                    {label}
                  </Text>
                </Stack>
                <Stack grow minWidth="none">
                  <Progress
                    size="sm"
                    value={s.probability * 100}
                    label={`${label} score`}
                    variant={
                      i === 0 && d.threshold !== null && s.probability >= d.threshold
                        ? 'default'
                        : 'pending'
                    }
                  />
                </Stack>
                <Text mono size="caption" tabular color={i === 0 ? undefined : 'muted'}>
                  {score(s.probability)}
                </Text>
              </Stack>
            );
          })}
        </Stack>
      )}
    </Stack>
  );
}
