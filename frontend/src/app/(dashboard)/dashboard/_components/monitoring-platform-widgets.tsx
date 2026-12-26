'use client';

/**
 * @tier 3 · dashboard-scoped. The widgets about what the agents run on: the memory of the host, the
 * models and their failed calls, the sandboxes, and the platform's own services.
 */

import type { ReactNode } from 'react';
import {
  Grid,
  List,
  ListItem,
  Progress,
  Stack,
  StatusDot,
  Text,
  type StatusDotProps,
} from '@keelgate/hades';
import { AgentAvatar, useNow } from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { ApiRoute } from '@keelgate/lib/routing/api-routes';
import type {
  Environment,
  ModelHealth,
  PartHealth,
  PlatformHealth,
  RuntimeCapacity,
} from '@keelgate/shared/api';
import type { InferenceUsageStatus } from '../../model-gateway/_types';
import { trendLabel } from '../../agents/_lib/insights';
import { PERIOD_TEXT } from '../../agents/_lib/spend';
import { fmtDuration } from '../../model-gateway/_components/analytics/chart-format';
import { resultWords } from '../../model-gateway/_components/log-words';
import type { DashboardPeriod, WidgetSize } from '../../_preferences/preferences.schema';
import {
  countOf,
  errorRate,
  memoryWords,
  partName,
  partState,
  percent,
  sandboxRows,
} from '../_lib/monitoring';
import { useResource } from '../_hooks/use-resource';
import { ageWords } from './live-sign';
import { SmallLine } from './small-line';
import {
  LeadFigure,
  LinkRow,
  LinkRows,
  Loaded,
  RankRow,
  Swatch,
  WidgetEmpty,
  WidgetFailed,
  WidgetLoading,
  namedCounts,
} from './widget-parts';

/** A line with a dot, for what needs a look inside a widget. */
function Note({
  tone,
  children,
}: {
  tone: NonNullable<StatusDotProps['status']>;
  children: ReactNode;
}) {
  return (
    <Stack direction="horizontal" align="baseline" gap="snug">
      <StatusDot status={tone} size="sm" aria-hidden />
      <Text as="span" size="caption" color="muted" style={{ lineHeight: 1.4 }}>
        {children}
      </Text>
    </Stack>
  );
}

const HELD = [
  { key: 'agent_bytes', label: 'Agents', color: 'var(--block-viz-1)' },
  { key: 'sandbox_bytes', label: 'Sandboxes', color: 'var(--block-viz-2)' },
  { key: 'other_bytes', label: 'Other work', color: 'var(--block-viz-3)' },
] as const;

export function CapacityWidget() {
  const now = useNow();
  return (
    <Loaded<{ data: RuntimeCapacity }> url={ApiRoute.runtimeCapacity} what="Capacity">
      {({ data: c }) => {
        if (!c.known || !c.read_at)
          return <WidgetEmpty>The figures of the host were not read yet</WidgetEmpty>;
        const { working, starting, draining, spare } = c.containers;
        const containers = [
          `${working} working`,
          starting > 0 ? `${starting} starting` : '',
          draining > 0 ? `${draining} finishing` : '',
          spare > 0 ? `${spare} spare` : '',
        ]
          .filter(Boolean)
          .join(', ');
        const shares = HELD.map((h) => ({ ...h, bytes: c[h.key] }));
        // Work that started before a smaller budget can hold more than there is now.
        const whole = Math.max(c.budget_bytes, c.reserved_bytes);
        return (
          <Stack gap="cozy" align="stretch">
            <LeadFigure value={`${memoryWords(c.free_bytes)} free`}>
              {`of ${memoryWords(c.budget_bytes)} that agents may hold`}
            </LeadFigure>
            <Stack
              direction="horizontal"
              role="img"
              aria-label={`Memory: ${shares.map((s) => `${s.label} ${memoryWords(s.bytes)}`).join(', ')}, free ${memoryWords(c.free_bytes)}`}
              style={{
                height: 8,
                gap: 2,
                borderRadius: 4,
                overflow: 'hidden',
                backgroundColor: 'var(--color-surface-overlay)',
              }}
            >
              {shares
                .filter((s) => s.bytes > 0)
                .map((s) => (
                  <Stack
                    key={s.key}
                    shrink
                    style={{
                      width: `${whole > 0 ? (s.bytes / whole) * 100 : 0}%`,
                      backgroundColor: s.color,
                    }}
                  />
                ))}
            </Stack>
            <Stack direction="horizontal" gap="cozy" wrap>
              {shares.map((s) => (
                <Stack key={s.key} direction="horizontal" align="center" gap="tight">
                  <Swatch color={s.color} />
                  <Text as="span" size="caption" color="muted" tabular>
                    {`${s.label} ${memoryWords(s.bytes)}`}
                  </Text>
                </Stack>
              ))}
            </Stack>
            {c.agents.length > 0 && (
              <LinkRows>
                {c.agents.slice(0, 3).map(({ agent, bytes }) => (
                  <LinkRow
                    key={agent.id}
                    leading={<AgentAvatar slug={agent.slug} size={24} />}
                    title={agent.name}
                    detail={`holds ${memoryWords(bytes)}`}
                    href={APP_ROUTES.agents.detail(agent.slug)}
                  />
                ))}
              </LinkRows>
            )}
            <Text size="caption" color="muted">
              {`Containers: ${containers}. The host has ${countOf(c.cpus, 'CPU')}, which runs share.`}
              {` These are limits, not use at the moment, read ${ageWords(now - Date.parse(c.read_at))} ago.`}
            </Text>
          </Stack>
        );
      }}
    </Loaded>
  );
}

/** "was 1.4%", or that there is nothing to compare with. */
const was = (value: number | null, format: (n: number) => string) =>
  value === null ? 'no figure before' : `was ${format(value)}`;

const requestsWords = (n: number) => n.toLocaleString('en-US');

/** So many models fit under the figures. */
const MODELS = 4;

export function ModelHealthWidget({ period, size }: { period: DashboardPeriod; size: WidgetSize }) {
  return (
    <Loaded<{ data: ModelHealth }> url={ApiRoute.modelHealth.window(period)} what="Model health">
      {({ data }) => {
        if (data.requests === 0)
          return <WidgetEmpty>No model was called in this period</WidgetEmpty>;
        const { text, previous } = PERIOD_TEXT[period];
        const figures: {
          label: string;
          of: (f: ModelHealth['buckets'][number] | ModelHealth['previous']) => number | null;
          format: (n: number) => string;
        }[] = [
          { label: 'Requests', of: (f) => f.requests, format: requestsWords },
          { label: 'Failed', of: errorRate, format: percent },
          { label: '95% answered within', of: (f) => f.p95_latency_ms, format: fmtDuration },
          { label: 'Prompt read from cache', of: (f) => f.cache_hit_rate, format: percent },
        ];
        return (
          <Stack gap="comfortable" align="stretch">
            <Grid cols={size === 'full' ? { base: 2, md: 4 } : 2} gap="comfortable">
              {figures.map(({ label, of, format }) => {
                const value = of(data);
                const before = of(data.previous);
                const words = value === null ? '–' : format(value);
                return (
                  <Stack key={label} gap="tight" minWidth="none">
                    <Text size="caption" color="muted" truncate title={label}>
                      {label}
                    </Text>
                    <Text size="lead" weight="strong" tabular>
                      {words}
                    </Text>
                    <Text size="caption" color="subtle" tabular>
                      {was(data.previous.requests > 0 ? before : null, format)}
                    </Text>
                    <SmallLine
                      name={label}
                      label={`${label} over the ${text}: ${words}, ${was(data.previous.requests > 0 ? before : null, format)}`}
                      format={format}
                      points={data.buckets.map((b) => ({
                        start: b.start,
                        label: trendLabel(period, b, data.time_zone),
                        value: of(b),
                      }))}
                    />
                  </Stack>
                );
              })}
            </Grid>
            <Stack gap="snug">
              <Text size="caption" color="muted">
                {`Compared with the ${previous}. The models with the most failed calls in the last 24 hours:`}
              </Text>
              <Models data={data} />
            </Stack>
          </Stack>
        );
      }}
    </Loaded>
  );
}

function Models({ data }: { data: ModelHealth }) {
  if (data.models.length === 0)
    return (
      <Text size="supporting" color="muted">
        No model was called in that time
      </Text>
    );
  return (
    <List>
      {data.models.slice(0, MODELS).map((m) => {
        const rate = errorRate(m) ?? 0;
        return (
          <ListItem key={m.model_id}>
            <Stack
              direction={{ base: 'vertical', md: 'horizontal' }}
              align="baseline"
              justify="between"
              gap={{ base: 'none', md: 'cozy' }}
              paddingBlock="tight"
              minWidth="none"
            >
              <Stack direction="horizontal" align="center" gap="snug" minWidth="none">
                <StatusDot
                  status={rate >= 0.1 ? 'error' : rate > 0.02 ? 'degraded' : 'healthy'}
                  size="sm"
                  aria-hidden
                />
                <Text size="supporting" truncate title={m.model_id}>
                  {m.model_id}
                </Text>
              </Stack>
              <Text size="caption" color="muted" tabular>
                {[
                  m.failed === 0
                    ? `none of ${requestsWords(m.requests)} failed`
                    : `${requestsWords(m.failed)} of ${requestsWords(m.requests)} failed, ${percent(rate)}`,
                  m.p95_latency_ms === null ? '' : `95% within ${fmtDuration(m.p95_latency_ms)}`,
                ]
                  .filter(Boolean)
                  .join(', ')}
              </Text>
            </Stack>
          </ListItem>
        );
      })}
    </List>
  );
}

export function ModelFailuresWidget({ period }: { period: DashboardPeriod }) {
  return (
    <Loaded<{ data: ModelHealth }>
      url={ApiRoute.modelHealth.window(period)}
      what="Failed model calls"
    >
      {({ data: { failures, failed, requests } }) => {
        if (failures.length === 0)
          return (
            <WidgetEmpty>
              {requests === 0
                ? 'No model was called in this period'
                : `None of ${countOf(requests, 'call')} failed`}
            </WidgetEmpty>
          );
        return (
          <Stack gap="cozy">
            <LeadFigure value={requestsWords(failed)}>
              {`of ${countOf(requests, 'call')} failed, ${percent(failed / requests)}`}
            </LeadFigure>
            <Stack align="stretch" style={{ marginInline: -8 }}>
              <List>
                {failures.map((f) => (
                  <RankRow
                    key={f.status}
                    name={resultWords(f.status as InferenceUsageStatus)}
                    value={requestsWords(f.count)}
                    share={f.count / failures[0]!.count}
                    detail={namedCounts(
                      f.models.map((m) => ({ name: m.model_id, count: m.count })),
                      f.models_total,
                      'model',
                    )}
                    href={`${APP_ROUTES.modelGateway.logs}?status=${encodeURIComponent(f.status)}`}
                  />
                ))}
              </List>
            </Stack>
          </Stack>
        );
      }}
    </Loaded>
  );
}

/** So many environments fit; the rest are on their page. */
const ENVIRONMENTS = 5;

export function SandboxesWidget() {
  return (
    <Loaded<{ data: Environment[] }> url={ApiRoute.environments.list()} what="Sandbox use">
      {({ data }) => {
        const rows = sandboxRows(data);
        if (rows.length === 0)
          return (
            <WidgetEmpty>
              No environment has enough measured runs yet, and no setup failed
            </WidgetEmpty>
          );
        return (
          <Stack gap="snug">
            <LinkRowsOfSandboxes rows={rows.slice(0, ENVIRONMENTS)} />
            {rows.length > ENVIRONMENTS && (
              <Text size="caption" color="muted">
                {`${countOf(rows.length - ENVIRONMENTS, 'more environment')} not shown`}
              </Text>
            )}
          </Stack>
        );
      }}
    </Loaded>
  );
}

function LinkRowsOfSandboxes({ rows }: { rows: ReturnType<typeof sandboxRows> }) {
  return (
    <List>
      {rows.map((r) => {
        const share = r.peakBytes !== null && r.limitBytes > 0 ? r.peakBytes / r.limitBytes : null;
        return (
          <ListItem key={r.id}>
            <Stack gap="tight" paddingBlock="snug" align="stretch">
              <Stack direction="horizontal" align="baseline" justify="between" gap="snug">
                <Text size="supporting" weight="emphasis" truncate title={r.name}>
                  {r.name}
                </Text>
                <Text size="caption" color="muted" tabular style={{ whiteSpace: 'nowrap' }}>
                  {r.peakBytes === null
                    ? 'too few measured runs'
                    : `at most ${memoryWords(r.peakBytes)} of ${memoryWords(r.limitBytes)}`}
                </Text>
              </Stack>
              {share !== null && (
                <Progress
                  size="sm"
                  label={`Highest memory use of ${r.name} against its limit`}
                  value={Math.round(Math.min(share, 1) * 100)}
                  variant={share >= 0.9 || r.outOfMemory > 0 ? 'degraded' : 'default'}
                />
              )}
              {r.outOfMemory > 0 && (
                <Note tone="error">
                  {`${r.outOfMemory} of ${countOf(r.runs, 'run')} ran out of memory`}
                </Note>
              )}
              {(r.failedSetups ?? 0) > 0 && (
                <Note tone="degraded">
                  {`The setup script failed for ${countOf(r.failedSetups!, 'agent')}`}
                </Note>
              )}
              {r.suggestion !== null && r.outOfMemory === 0 && (
                <Text size="caption" color="muted">
                  {r.suggestion}
                </Text>
              )}
            </Stack>
          </ListItem>
        );
      })}
    </List>
  );
}

/** An event reaches the log within a second or two. Longer than this, the relay lags. */
const RELAY_LAG_SECONDS = 30;

function Part({ part }: { part: PartHealth }) {
  const { tone, words } = partState(part);
  return (
    <ListItem>
      <Stack direction="horizontal" align="center" gap="snug" paddingBlock="tight" minWidth="none">
        <StatusDot status={tone} size="sm" aria-hidden />
        <Stack grow minWidth="none">
          <Text size="supporting" truncate>
            {partName(part.id)}
          </Text>
        </Stack>
        <Text size="caption" color="muted" tabular style={{ whiteSpace: 'nowrap' }}>
          {words}
        </Text>
      </Stack>
    </ListItem>
  );
}

function EventRelay({ relay }: { relay: PlatformHealth['event_relay'] }) {
  if (relay === null)
    return <Note tone="degraded">The events on their way to the log could not be read</Note>;
  const { waiting, oldest_waiting_seconds: oldest, dead, counted_up_to: most } = relay;
  const counted = (n: number) =>
    n >= most ? `${most.toLocaleString('en-US')} or more events` : countOf(n, 'event');
  return (
    <>
      <Note tone={oldest > RELAY_LAG_SECONDS ? 'degraded' : 'healthy'}>
        {waiting === 0
          ? 'No event waits to be recorded'
          : `${counted(waiting)} ${waiting === 1 ? 'waits' : 'wait'} to be recorded, the oldest for ${ageWords(oldest * 1000)}`}
      </Note>
      {dead > 0 && <Note tone="error">{`${counted(dead)} could not be recorded`}</Note>}
    </>
  );
}

export function ServicesWidget() {
  const { resource, retry } = useResource<{ data: PlatformHealth }>(ApiRoute.platformHealth);
  if (resource.status === 'loading') return <WidgetLoading rows={6} />;
  if (resource.status === 'failed')
    return resource.code === 403 ? (
      <WidgetEmpty>Only the organization that manages the platform sees its services</WidgetEmpty>
    ) : (
      <WidgetFailed what="The services" code={resource.code} onRetry={retry} />
    );
  const { services, dependencies, event_relay: relay } = resource.data.data;
  const parts = [...services, ...dependencies];
  const well = parts.filter((p) => p.status === 'up').length;
  return (
    <Stack gap="cozy" align="stretch">
      <LeadFigure value={`${well} of ${parts.length}`}>
        {well === parts.length
          ? 'parts of the platform are up'
          : 'parts of the platform are up and quick'}
      </LeadFigure>
      <Grid cols={{ base: 1, sm: 2 }} gapX="relaxed" gapY="none">
        {[
          parts.slice(0, Math.ceil(parts.length / 2)),
          parts.slice(Math.ceil(parts.length / 2)),
        ].map((half, i) => (
          <List key={i}>
            {half.map((p) => (
              <Part key={p.id} part={p} />
            ))}
          </List>
        ))}
      </Grid>
      <Stack gap="tight">
        <EventRelay relay={relay} />
      </Stack>
    </Stack>
  );
}
