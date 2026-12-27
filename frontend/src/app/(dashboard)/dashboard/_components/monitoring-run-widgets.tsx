'use client';

/**
 * @tier 3 · dashboard-scoped. The widgets about how runs go: how they ended over time, why some
 * failed, what the queue waits for, and how each agent does.
 */

import { Fragment } from 'react';
import Link from 'next/link';
import {
  Anchor,
  List,
  ListItem,
  Sparkline,
  Stack,
  StatusDot,
  Table,
  TableBody,
  TableCell,
  TableHeader,
  TableRow,
  Text,
} from '@keelgate/hades';
import { AgentAvatar, RowLink, useIsWide, useNow, useTimeZone } from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { ApiRoute } from '@keelgate/lib/routing/api-routes';
import { runErrorWords, isRunErrorCode } from '@keelgate/lib/run-errors';
import { waitWords } from '@keelgate/lib/run-wait';
import type {
  AgentActivity,
  AgentInsightsResponse,
  QueuedRun,
  RunActivity,
  RunFailures,
} from '@keelgate/shared/api';
import { trendLabel } from '../../agents/_lib/insights';
import { PERIOD_TEXT } from '../../agents/_lib/spend';
import { formatDuration, shortElapsed } from '../../agents/_types';
import { fmtSpend } from '../../model-gateway/_components/analytics/chart-format';
import { runsHref } from '../../runs/_types';
import { usePermissions } from '../../_components/permissions-provider';
import { isEntryVisible } from '../../_utils/nav-layout';
import type { DashboardPeriod, WidgetSize } from '../../_preferences/preferences.schema';
import {
  changeWords,
  countOf,
  endedRuns,
  percent,
  queueGroups,
  queueTitle,
  successRate,
} from '../_lib/monitoring';
import { useResource } from '../_hooks/use-resource';
import { BucketChart, Head } from './bucket-chart';
import {
  LeadFigure,
  LinkRow,
  LinkRows,
  Loaded,
  RankRow,
  WidgetEmpty,
  namedCounts,
} from './widget-parts';

/** What a slice of time covers: "09:00 to 12:00" of the last day, else its days. */
export function bucketTitle(
  period: DashboardPeriod,
  bucket: { start: string; end: string },
  timeZone: string,
): string {
  if (period !== '24h') return trendLabel('30d', bucket, timeZone);
  const at = (time: string) => trendLabel('24h', { start: time, end: time }, timeZone);
  return `${at(bucket.start)} to ${at(bucket.end)}`;
}

export function RunTrendWidget({ period }: { period: DashboardPeriod }) {
  const { text, previous } = PERIOD_TEXT[period];
  return (
    <Loaded<{ data: RunActivity }> url={ApiRoute.runs.activity(period)} what="Runs over time">
      {({ data }) => {
        const ended = endedRuns(data);
        if (ended === 0) return <WidgetEmpty>No run ended in this period</WidgetEmpty>;
        const { buckets, time_zone: zone } = data;
        const window = {
          endedAfter: buckets[0]!.start,
          endedBefore: buckets.at(-1)!.end,
          quick: 'failed',
        } as const;
        const change = changeWords(ended, endedRuns(data.previous));
        return (
          <Stack gap="cozy" align="stretch">
            <LeadFigure value={ended.toLocaleString('en-US')}>
              {change === null
                ? `ended, none in the ${previous}`
                : `ended, ${change === 'no change' ? 'as many as' : `${change} on`} the ${previous}`}
            </LeadFigure>
            <BucketChart
              label={`Runs that ended in the ${text}: ${data.completed} completed, ${data.failed} failed, ${data.budget_exhausted} stopped at a budget`}
              series={[
                { key: 'completed', label: 'Completed' },
                {
                  key: 'failed',
                  label: 'Failed',
                  href: runsHref({ ...window, outcome: 'failed' }),
                },
                {
                  key: 'budget_exhausted',
                  label: 'Stopped at budget',
                  href: runsHref({ ...window, error: 'budget_exhausted' }),
                },
              ]}
              rows={buckets.map((b) => ({
                start: b.start,
                label: trendLabel(period, b, zone),
                title: bucketTitle(period, b, zone),
                href: runsHref({ endedAfter: b.start, endedBefore: b.end, outcome: 'ended' }),
                completed: b.completed,
                failed: b.failed,
                budget_exhausted: b.budget_exhausted,
              }))}
            />
          </Stack>
        );
      }}
    </Loaded>
  );
}

/** So many reasons fit; the rest are counted. */
const REASONS = 6;

export function FailuresWidget({ period }: { period: DashboardPeriod }) {
  return (
    <Loaded<{ data: RunFailures }> url={ApiRoute.runs.failures(period)} what="Why runs failed">
      {({ data: { reasons, total, capped, from, to } }) => {
        if (reasons.length === 0) return <WidgetEmpty>No run failed in this period</WidgetEmpty>;
        const more = reasons.length - REASONS;
        return (
          <Stack gap="cozy">
            <LeadFigure value={total.toLocaleString('en-US')}>
              {capped
                ? 'runs did not complete, the newest of this period'
                : `${total === 1 ? 'run' : 'runs'} did not complete`}
            </LeadFigure>
            <Stack align="stretch" style={{ marginInline: -8 }}>
              <List>
                {reasons.slice(0, REASONS).map((r) => (
                  <RankRow
                    key={r.error}
                    name={runErrorWords(r.error)}
                    value={r.count.toLocaleString('en-US')}
                    share={r.count / reasons[0]!.count}
                    detail={namedCounts(
                      r.agents.slice(0, 3).map(({ agent, count }) => ({ name: agent.name, count })),
                      r.agents_total,
                      'agent',
                    )}
                    {...(isRunErrorCode(r.error) && {
                      href: runsHref({ error: r.error, endedAfter: from, endedBefore: to }),
                    })}
                  />
                ))}
              </List>
            </Stack>
            {more > 0 && (
              <Text size="caption" color="muted">
                {`${countOf(more, 'more reason')} not shown`}
              </Text>
            )}
          </Stack>
        );
      }}
    </Loaded>
  );
}

/** So many different waits fit; the rest are counted. */
const WAITS = 4;

export function QueueWidget() {
  const now = useNow();
  const timeZone = useTimeZone();
  const clock = (iso: string) =>
    new Date(iso).toLocaleTimeString('en-GB', { hour: '2-digit', minute: '2-digit', timeZone });
  return (
    <Loaded<{ data: QueuedRun[]; total?: number }> url={ApiRoute.runs.queue([])} what="The queue">
      {({ data, total = data.length }) => {
        const groups = queueGroups(data);
        if (groups.length === 0) return <WidgetEmpty>No run waits</WidgetEmpty>;
        const longest = shortElapsed(now - Math.min(...groups.map((g) => g.since)));
        const more = groups.length - WAITS;
        return (
          <Stack gap="cozy">
            <LeadFigure value={total.toLocaleString('en-US')}>
              {total === 1 ? `run waits, for ${longest}` : `runs wait, the longest for ${longest}`}
            </LeadFigure>
            <LinkRows>
              {groups.slice(0, WAITS).map((g) => {
                // The place in line is of one run, and the entry is of all that wait for the same.
                const first = { ...g.runs[0]!, place: 0, others_ahead: false };
                return (
                  <ListItem key={g.key}>
                    <Stack
                      direction="horizontal"
                      gap="cozy"
                      position="relative"
                      paddingBlock="snug"
                      paddingInline="snug"
                      minWidth="none"
                    >
                      <Stack shrink style={{ paddingTop: 6 }}>
                        <StatusDot
                          status={first.reason === 'retry' ? 'degraded' : 'pending'}
                          size="sm"
                          aria-hidden
                        />
                      </Stack>
                      <Stack gap="none" grow minWidth="none">
                        <RowLink
                          href={
                            g.runs.length === 1
                              ? APP_ROUTES.agents.run(first.agent.slug, first.run_id)
                              : runsHref({ quick: 'active' })
                          }
                        >
                          {queueTitle(g)}
                        </RowLink>
                        <Text size="caption" color="muted">
                          {waitWords(first, clock)}
                        </Text>
                      </Stack>
                      <Stack shrink>
                        <Text size="caption" color="subtle" tabular title="The longest wait">
                          {shortElapsed(now - g.since)}
                        </Text>
                      </Stack>
                    </Stack>
                  </ListItem>
                );
              })}
            </LinkRows>
            {more > 0 && (
              <Text size="caption" color="muted">
                {`${countOf(more, 'more cause')} not shown`}
              </Text>
            )}
          </Stack>
        );
      }}
    </Loaded>
  );
}

const AGENTS = 8;

const minutes = (ms: number) => formatDuration(ms).replace(/m \d+s$/, 'm');

/** The tone of an agent whose runs fail; a few failures among many runs are no reason to look. */
const healthTone = (a: AgentActivity) =>
  successRate(a) >= 0.9 ? 'healthy' : successRate(a) >= 0.7 ? 'degraded' : 'error';

export function AgentHealthWidget({ period, size }: { period: DashboardPeriod; size: WidgetSize }) {
  const wide = useIsWide() && size === 'full';
  const { scopes } = usePermissions();
  const maySpend = isEntryVisible(
    { requiredScope: 'agents:usage:read', allowNarrowerScope: true },
    scopes,
  );
  const spend = useResource<AgentInsightsResponse>(
    maySpend ? ApiRoute.agentInsights.window(period) : null,
  ).resource;
  const costs =
    spend.status === 'ready'
      ? new Map(spend.data.usage.map((u) => [u.agent_slug, u.estimated_cost_usd]))
      : null;
  /** An agent without a row spent nothing; without the figures nothing is known. */
  const spent = (slug: string) => (costs === null ? '–' : fmtSpend(costs.get(slug) ?? 0));

  return (
    <Loaded<{ data: RunActivity }> url={ApiRoute.runs.activity(period)} what="Agent health">
      {({ data: { agents, agents_total: total } }) => {
        if (agents.length === 0) return <WidgetEmpty>No run ended in this period</WidgetEmpty>;
        const shown = agents.slice(0, AGENTS);
        return (
          <Stack gap="snug">
            {wide ? (
              <Table>
                <TableHeader>
                  <TableRow>
                    <Head>Agent</Head>
                    <Head align="right">Runs</Head>
                    <Head align="right">Completed</Head>
                    <Head align="right">95% within</Head>
                    <Fragment>{maySpend && <Head align="right">Spend</Head>}</Fragment>
                    <Head align="right">Runs over time</Head>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {shown.map((a) => (
                    <TableRow key={a.agent.id} style={{ position: 'relative' }}>
                      <TableCell style={{ padding: '8px 8px 8px 0', maxWidth: 0, width: '34%' }}>
                        <Stack direction="horizontal" align="center" gap="snug" minWidth="none">
                          <AgentAvatar slug={a.agent.slug} size={20} />
                          <RowLink href={APP_ROUTES.agents.detail(a.agent.slug)}>
                            {a.agent.name}
                          </RowLink>
                        </Stack>
                      </TableCell>
                      <TableCell style={NUMBER}>{endedRuns(a).toLocaleString('en-US')}</TableCell>
                      <TableCell style={NUMBER}>
                        <Stack direction="horizontal" align="center" justify="end" gap="snug">
                          <StatusDot status={healthTone(a)} size="sm" aria-hidden />
                          {percent(successRate(a))}
                        </Stack>
                      </TableCell>
                      <TableCell style={NUMBER}>{a.p95_ms > 0 ? minutes(a.p95_ms) : '–'}</TableCell>
                      {maySpend && <TableCell style={NUMBER}>{spent(a.agent.slug)}</TableCell>}
                      <TableCell style={{ ...NUMBER, width: 132 }}>
                        <Sparkline
                          values={a.trend}
                          height={20}
                          label={`Runs over time: ${a.trend.join(', ')}`}
                        />
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            ) : (
              <LinkRows>
                {shown.map((a) => (
                  <LinkRow
                    key={a.agent.id}
                    leading={
                      <Stack direction="horizontal" align="center" gap="snug">
                        <StatusDot status={healthTone(a)} size="sm" aria-hidden />
                        <AgentAvatar slug={a.agent.slug} size={24} />
                      </Stack>
                    }
                    title={a.agent.name}
                    detail={[
                      `${percent(successRate(a))} of ${endedRuns(a).toLocaleString('en-US')} completed`,
                      a.p95_ms > 0 ? `95% in ${minutes(a.p95_ms)}` : '',
                      maySpend && costs !== null ? spent(a.agent.slug) : '',
                    ]
                      .filter(Boolean)
                      .join(', ')}
                    href={APP_ROUTES.agents.detail(a.agent.slug)}
                  />
                ))}
              </LinkRows>
            )}
            {total > shown.length && (
              <Anchor asChild size="sm">
                <Link href={APP_ROUTES.agents.list}>{`${total - shown.length} more agents`}</Link>
              </Anchor>
            )}
          </Stack>
        );
      }}
    </Loaded>
  );
}

const NUMBER = {
  padding: '8px 0 8px 12px',
  textAlign: 'right',
  whiteSpace: 'nowrap',
  fontVariantNumeric: 'tabular-nums',
} as const;
