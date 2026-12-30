'use client';

/**
 * @tier 3 — dashboard-scoped. The widgets about runs: the figures at a glance, what needs a person,
 * what runs now, the newest runs, and how runs ended.
 */

import type { ReactNode } from 'react';
import Link from 'next/link';
import {
  Anchor,
  Button,
  Icon,
  MetricStrip,
  Stack,
  StatusDot,
  Text,
  type Metric,
} from '@keelgate/hades';
import { AgentAvatar, RUN_AVATAR_STATE, RUN_STATE_DISPLAY, useNow } from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { ApiRoute } from '@keelgate/lib/routing/api-routes';
import { fmtTokens, fmtUsd } from '@keelgate/utils';
import type {
  AgentInsightsResponse,
  AgentRunStats,
  Integration,
  RunActivity,
  RunsPageResponse,
  RunWithAttribution,
  TriggerList,
} from '@keelgate/shared/api';
import { DurationHistogram } from '../../agents/[slug]/_components/duration-histogram';
import { spendChange } from '../../agents/_lib/spend';
import { formatDuration, runTitle, shortElapsed } from '../../agents/_types';
import { usePermissions } from '../../_components/permissions-provider';
import { useWaitingProposals } from '../../_components/waiting-proposals';
import { isEntryVisible } from '../../_utils/nav-layout';
import type { DashboardPeriod } from '../../_preferences/preferences.schema';
import { runsHref } from '../../runs/_types';
import { FAILED_FOR_MS, attentionItems, type AttentionItem } from '../_lib/attention';
import { changeWords } from '../_lib/monitoring';
import { triggerWindow } from '../_lib/widgets';
import type { Resource } from '../_lib/resource-store';
import { useResource } from '../_hooks/use-resource';
import {
  LinkRow,
  LinkRows,
  Loaded,
  WidgetEmpty,
  WidgetFailed,
  WidgetLoading,
} from './widget-parts';

const LIVE = 'pending,starting,active,completing';
const runsUrl = (query: Record<string, string>) =>
  `${ApiRoute.runs.list()}?${new URLSearchParams(query).toString()}`;

/** Whether the person may read the usage of any agent, or of what the scope names. */
function useMayRead(requiredScope: string, allowNarrowerScope = false): boolean {
  const { scopes } = usePermissions();
  return isEntryVisible({ requiredScope, allowNarrowerScope }, scopes);
}

const dataOf = <T,>(resource: Resource<T>): T | null =>
  resource.status === 'ready' ? resource.data : null;

const minutes = (ms: number) => formatDuration(ms).replace(/m \d+s$/, 'm');

function RunsLink({ query, children }: { query: string; children: string }) {
  return (
    <Anchor asChild>
      <Link href={`${APP_ROUTES.runs}?${query}`}>{children}</Link>
    </Anchor>
  );
}

/** "up 18%, 30.0M tokens" */
function spendHint(insights: AgentInsightsResponse): string {
  const change = spendChange(insights.total_cost_usd, insights.previous_total_usd);
  const tokens = insights.usage.reduce((n, u) => n + u.total_tokens, 0);
  return (
    [
      change === null
        ? ''
        : change === 0
          ? 'no change'
          : `${change > 0 ? 'up' : 'down'} ${Math.abs(change)}%`,
      tokens > 0 ? `${fmtTokens(tokens)} tokens` : '',
    ]
      .filter(Boolean)
      .join(', ') || 'no usage yet'
  );
}

/** "up 12%, 93% completed": the change on the previous period, where there is one, then the fact. */
const withChange = (change: string | null, fact: string) =>
  change === null ? fact : `${change}, ${fact}`;

export function OverviewWidget({ period }: { period: DashboardPeriod }) {
  const maySpend = useMayRead('agents:usage:read', true);
  const { resource, retry } = useResource<{ data: AgentRunStats | null }>(
    ApiRoute.runs.stats(period),
  );
  const spend = useResource<AgentInsightsResponse>(
    maySpend ? ApiRoute.agentInsights.window(period) : null,
  ).resource;
  const activity = useResource<{ data: RunActivity }>(ApiRoute.runs.activity(period)).resource;
  if (resource.status === 'failed')
    return <WidgetFailed what="The run figures" code={resource.code} onRetry={retry} />;

  const stats = dataOf(resource)?.data ?? null;
  const insights = dataOf(spend);
  // The comparison is an extra: without it the figures stand alone.
  const previous = dataOf(activity)?.data.previous;
  const waiting = stats?.current.by_state.idle ?? 0;
  const live = stats?.current.live ?? 0;
  const finished = stats ? stats.completed + stats.failed : 0;
  const metrics: Metric[] = [
    {
      id: 'waiting',
      label: 'Waiting',
      value: stats ? waiting.toLocaleString('en-US') : '–',
      hint:
        waiting > 0 ? <RunsLink query="quick=waiting">Open and reply</RunsLink> : 'no one is asked',
      ...(waiting > 0 && { tone: 'degraded' }),
    },
    {
      id: 'running',
      label: 'Running',
      value: stats ? live.toLocaleString('en-US') : '–',
      hint: live > 0 ? `longest ${minutes(stats!.current.longest_live_ms)}` : 'nothing running',
    },
    {
      id: 'finished',
      label: 'Finished runs',
      value: stats ? finished.toLocaleString('en-US') : '–',
      hint:
        finished > 0
          ? withChange(
              changeWords(finished, previous && previous.completed + previous.failed),
              `${Math.round((stats!.completed / finished) * 100)}% completed`,
            )
          : 'none in this period',
    },
    {
      id: 'median',
      label: 'Median run',
      value: finished > 0 ? formatDuration(stats!.durations.median_ms) : '–',
      hint:
        finished > 0
          ? withChange(
              changeWords(stats!.durations.median_ms, previous?.median_ms),
              `95% within ${minutes(stats!.durations.p95_ms)}`,
            )
          : ' ',
    },
    ...(maySpend
      ? [
          {
            id: 'spend',
            label: 'Spend',
            value: insights ? fmtUsd(insights.total_cost_usd) : '–',
            hint: insights
              ? spendHint(insights)
              : spend.status === 'failed'
                ? 'did not load'
                : 'loading',
          },
        ]
      : []),
  ];
  return (
    <MetricStrip
      aria-label="At a glance"
      metrics={metrics}
      loading={resource.status === 'loading'}
    />
  );
}

/** At most this many entries, so one kind of trouble does not fill the page. */
const ATTENTION_ROWS = 7;
const HOUR_MS = 3_600_000;

/** How many entries have no row, and the lists that hold the runs and the proposals among them. */
function NotShown({
  hidden,
  more,
  failedSince,
}: {
  hidden: readonly AttentionItem[];
  /** There are runs that were not read, so the number is the least it can be. */
  more: boolean;
  failedSince: string;
}) {
  const n = hidden.length.toLocaleString('en-US');
  const holds = (run: AttentionItem['run']) => hidden.some((item) => item.run === run);
  return (
    <Stack direction="horizontal" align="baseline" gap="cozy" wrap>
      <Text size="caption" color="muted">
        {more ? `At least ${n} more not shown` : `${n} more not shown`}
      </Text>
      {holds('waiting') && (
        <Anchor asChild size="sm">
          <Link href={runsHref({ quick: 'waiting' })}>All waiting runs</Link>
        </Anchor>
      )}
      {holds('failed') && (
        <Anchor asChild size="sm">
          <Link href={runsHref({ quick: 'failed', endedAfter: failedSince })}>All failed runs</Link>
        </Anchor>
      )}
      {hidden.some((item) => item.proposals) && (
        <Anchor asChild size="sm">
          <Link href={APP_ROUTES.memory.list}>Memory proposals</Link>
        </Anchor>
      )}
    </Stack>
  );
}

const readStatus = ({ data, error, loading }: ReturnType<typeof useWaitingProposals>) =>
  loading ? 'loading' : error && !data ? 'failed' : 'ready';

export function AttentionWidget({ period }: { period: DashboardPeriod }) {
  const now = useNow();
  const mayTriggers = useMayRead('triggers:read');
  const mayIntegrations = useMayRead('platform:integrations:read');
  const maySpend = useMayRead('agents:usage:read', true);
  const waiting = useResource<RunsPageResponse>(runsUrl({ state: 'idle', limit: '20' }));
  // By the hour, so that the address stays the same from one tick of the clock to the next.
  const failedSince = new Date(Math.floor(now / HOUR_MS) * HOUR_MS - FAILED_FOR_MS).toISOString();
  const failed = useResource<RunsPageResponse>(
    runsUrl({ state: 'failed,budget_exhausted', ended_after: failedSince, limit: '20' }),
  );
  const triggers = useResource<{ data: TriggerList }>(
    mayTriggers ? ApiRoute.triggers.list({ window: triggerWindow(period) }) : null,
  );
  const integrations = useResource<{ data: { integrations: Integration[] } }>(
    mayIntegrations ? ApiRoute.integrations.list() : null,
  );
  const spend = useResource<AgentInsightsResponse>(
    maySpend ? ApiRoute.agentInsights.window(period) : null,
  );
  // The top bar shows the same figure, so both take it from one read.
  const proposals = useWaitingProposals();

  const sources = [
    { name: 'waiting runs', read: true, ...waiting },
    { name: 'failed runs', read: true, ...failed },
    { name: 'triggers', read: mayTriggers, ...triggers },
    { name: 'integrations', read: mayIntegrations, ...integrations },
    { name: 'budgets', read: maySpend, ...spend },
    {
      name: 'memory proposals',
      read: proposals.loading || Boolean(proposals.data ?? proposals.error),
      resource: { status: readStatus(proposals) },
      retry: proposals.retry,
    },
  ].filter((s) => s.read);
  // The figures arrive without budgets when the gateway could not read them.
  const noBudgets = spend.resource.status === 'ready' && !spend.resource.data.budgets;
  const broken = sources.filter(
    (s) => s.resource.status === 'failed' || (s.name === 'budgets' && noBudgets),
  );
  const items = attentionItems(
    {
      waiting: dataOf(waiting.resource)?.data,
      proposals: proposals.data,
      failed: dataOf(failed.resource)?.data,
      triggers: dataOf(triggers.resource)?.data.triggers,
      integrations: dataOf(integrations.resource)?.data.integrations,
      budgets: dataOf(spend.resource)?.budgets,
    },
    now,
  );
  const retry = () => broken.forEach((s) => s.retry());

  if (broken.length === sources.length)
    return <WidgetFailed what="What needs attention" code={0} onRetry={retry} />;
  // Entries that are known show at once; only an empty list waits for every source.
  if (items.length === 0 && sources.some((s) => s.resource.status === 'loading'))
    return <WidgetLoading />;
  return (
    <Stack gap="snug" grow>
      {items.length === 0 && broken.length === 0 && (
        <WidgetEmpty>Nothing needs you right now</WidgetEmpty>
      )}
      {items.length > 0 && (
        <LinkRows>
          {items.slice(0, ATTENTION_ROWS).map((item) => (
            <LinkRow
              key={item.id}
              leading={
                <AttentionMark
                  tone={item.tone}
                  slug={item.agentSlug}
                  icon={item.proposals ? 'library' : 'triangle-alert'}
                />
              }
              title={item.title}
              detail={item.detail}
              href={item.href}
              at={item.at}
            />
          ))}
        </LinkRows>
      )}
      {items.length > ATTENTION_ROWS && (
        <NotShown
          hidden={items.slice(ATTENTION_ROWS)}
          more={[waiting, failed].some((runs) => Boolean(dataOf(runs.resource)?.next_cursor))}
          failedSince={failedSince}
        />
      )}
      {broken.length > 0 && (
        <Stack direction="horizontal" align="center" gap="snug" wrap role="alert">
          <Text size="caption" color="muted">
            {`Did not load: ${broken.map((s) => s.name).join(', ')}.`}
          </Text>
          <Button size="xs" variant="ghost" onClick={retry}>
            Try again
          </Button>
        </Stack>
      )}
    </Stack>
  );
}

/** The agent an entry is about, with the state as a dot; an icon where it is about no agent. */
function AttentionMark({
  tone,
  slug,
  icon,
}: {
  tone: 'degraded' | 'error';
  slug?: string | undefined;
  icon: 'library' | 'triangle-alert';
}) {
  return (
    <Stack direction="horizontal" align="center" gap="snug" aria-hidden>
      <StatusDot status={tone} size="sm" />
      <Stack align="center" justify="center" style={{ width: 24, height: 24 }}>
        {slug ? (
          <AgentAvatar slug={slug} size={24} state={tone === 'error' ? 'blocked' : 'waiting'} />
        ) : (
          <Icon name={icon} size="sm" color="muted" />
        )}
      </Stack>
    </Stack>
  );
}

function RunLink({ run, detail, at }: { run: RunWithAttribution; detail: ReactNode; at?: string }) {
  const slug = run.agent_slug ?? run.agent_type_id;
  const title = runTitle({ summary: run.summary ?? null, state: run.state });
  return (
    <LinkRow
      leading={<AgentAvatar slug={slug} size={24} state={RUN_AVATAR_STATE[run.state]} />}
      title={title.text}
      known={title.known}
      detail={detail}
      href={APP_ROUTES.agents.run(slug, run.id)}
      at={at}
    />
  );
}

const stateOf = ({ state }: RunWithAttribution) =>
  state === 'budget_exhausted'
    ? 'stopped at budget'
    : (RUN_STATE_DISPLAY[state]?.label ?? state).toLowerCase();

const agentName = (run: RunWithAttribution) => run.agent_name ?? 'An agent';

export function LiveWidget() {
  const now = useNow();
  return (
    <Loaded<RunsPageResponse> url={runsUrl({ state: LIVE, limit: '7' })} what="Running runs">
      {({ data }) =>
        data.length === 0 ? (
          <WidgetEmpty>No agent is running right now</WidgetEmpty>
        ) : (
          <LinkRows>
            {data.map((run) => (
              <RunLink
                key={run.id}
                run={run}
                detail={
                  run.started_at
                    ? `${agentName(run)}, running for ${shortElapsed(now - Date.parse(run.started_at))}`
                    : `${agentName(run)}, ${run.state === 'pending' ? 'queued' : 'starting'}`
                }
              />
            ))}
          </LinkRows>
        )
      }
    </Loaded>
  );
}

export function RecentWidget() {
  return (
    <Loaded<RunsPageResponse> url={runsUrl({ limit: '7' })} what="Recent runs" rows={7}>
      {({ data }) =>
        data.length === 0 ? (
          <WidgetEmpty>No runs yet</WidgetEmpty>
        ) : (
          <LinkRows>
            {data.map((run) => (
              <RunLink
                key={run.id}
                run={run}
                at={run.created_at}
                detail={`${agentName(run)}, ${stateOf(run)}`}
              />
            ))}
          </LinkRows>
        )
      }
    </Loaded>
  );
}

function Figure({ label, value, detail }: { label: string; value: string; detail?: string }) {
  return (
    <Stack gap="tight" grow minWidth="none">
      <Text size="caption" color="muted">
        {label}
      </Text>
      <Text size="lead" weight="strong" tabular>
        {value}
      </Text>
      {detail !== undefined && (
        <Text size="caption" color="subtle">
          {detail}
        </Text>
      )}
    </Stack>
  );
}

export function ResultsWidget({ period }: { period: DashboardPeriod }) {
  return (
    <Loaded<{ data: AgentRunStats | null }> url={ApiRoute.runs.stats(period)} what="Run results">
      {({ data: stats }) => {
        const finished = stats ? stats.completed + stats.failed : 0;
        if (!stats || finished === 0)
          return <WidgetEmpty>No run finished in this period</WidgetEmpty>;
        const share = (n: number) => `${Math.round((n / finished) * 100)}%`;
        return (
          <Stack gap="relaxed" align="stretch">
            <Stack direction="horizontal" gap="comfortable">
              <Figure
                label="Completed"
                value={stats.completed.toLocaleString('en-US')}
                detail={share(stats.completed)}
              />
              <Figure
                label="Failed"
                value={stats.failed.toLocaleString('en-US')}
                detail={share(stats.failed)}
              />
              <Figure
                label="Started by triggers"
                value={stats.triggered.toLocaleString('en-US')}
                detail={`of ${stats.total.toLocaleString('en-US')} started`}
              />
            </Stack>
            <DurationHistogram durations={stats.durations} finished={finished} />
          </Stack>
        );
      }}
    </Loaded>
  );
}
