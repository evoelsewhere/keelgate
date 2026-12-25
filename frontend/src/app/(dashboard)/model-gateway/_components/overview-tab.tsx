'use client';

/**
 * @tier 3 — model-gateway-scoped. The gateway's landing page: its health, the last seven days in
 * one strip, requests and errors, and what costs most.
 */
import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { Button, Card, EmptyState, Grid, MetricStrip, Stack } from '@keelgate/hades';
import type { Metric } from '@keelgate/hades';
import { PageHeader, useNow } from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { fmtNumCompact } from '@keelgate/utils';
import type {
  AnalyticsBucket,
  AnalyticsCostByModel,
  AnalyticsKPIs,
  InferenceUsageRecord,
  ModelRow,
} from '../_types';
import { dayIn, daysBefore } from '@keelgate/lib/time-zone';
import { fillDays } from '../_utils/fill-days';
import type { FilledBucket } from '../_utils/fill-days';
import { fmtDuration, fmtSpend } from './analytics/chart-format';
import { StatusLabel } from './analytics/status-label';
import { ModelAvailability, RecentRequestsCard, TopModelsCard } from './overview-cards';
import { OverviewCharts } from './overview-charts';

// ── Overview data shape ───────────────────────────────────────────────────────

export interface OverviewData {
  /** The time zone whose days the buckets are. */
  timeZone: string;
  /** The last 30 days: the charts, the week before and the spend per model. */
  month: { buckets: AnalyticsBucket[]; costByModel: AnalyticsCostByModel[] } | null;
  /** The last 7 days, with what daily buckets cannot give: latency and the share from cache. */
  week: { buckets: AnalyticsBucket[]; kpis: AnalyticsKPIs } | null;
}

const NOT_AVAILABLE = 'Not available';

/** From this share of failed requests on, the gateway reads as degraded. */
const DEGRADED_FROM = 0.1;

// ── Figures ───────────────────────────────────────────────────────────────────

/** Every day from `back` days ago to today, the gateway's days without requests included. */
function lastDays(buckets: AnalyticsBucket[], today: string, back: number): FilledBucket[] {
  const from = daysBefore(today, back);
  return fillDays(buckets, from, today).filter((b) => b.date >= from);
}

interface Span {
  requests: number;
  failed: number;
  spend: number;
  tokens: number;
}

function sum(buckets: FilledBucket[]): Span {
  return buckets.reduce(
    (span, b) => ({
      requests: span.requests + b.requests,
      failed: span.failed + b.failed_requests,
      spend: span.spend + b.estimated_cost_usd,
      tokens: span.tokens + b.prompt_tokens + b.completion_tokens,
    }),
    { requests: 0, failed: 0, spend: 0, tokens: 0 },
  );
}

const rate = (span: Span) => (span.requests > 0 ? span.failed / span.requests : 0);

interface Changes {
  requests?: string;
  errors?: string;
  spend?: string;
}

const ON_THE_WEEK = ' on the week before';

/** "up 4.0% on the week before", or nothing where that week had none. */
function percentChange(now: number, before: number): string | undefined {
  if (before <= 0) return undefined;
  const percent = ((now - before) / before) * 100;
  if (Math.abs(percent) < 0.05) return `no change${ON_THE_WEEK}`;
  return `${percent > 0 ? 'up' : 'down'} ${Math.abs(percent).toFixed(1)}%${ON_THE_WEEK}`;
}

/** A share changes in points: a percentage of a percentage would mislead. */
function pointChange(now: Span, before: Span): string | undefined {
  if (now.requests === 0 || before.requests === 0) return undefined;
  const points = (rate(now) - rate(before)) * 100;
  if (Math.abs(points) < 0.05) return `no change${ON_THE_WEEK}`;
  return `${points > 0 ? 'up' : 'down'} ${Math.abs(points).toFixed(1)} points${ON_THE_WEEK}`;
}

/**
 * The last 7 complete days against the 7 before them. Today is not over, so it is left out, and
 * nothing is compared unless the data reaches back over all 14.
 */
function changes(month: AnalyticsBucket[], today: string): Changes {
  const first = month.map((b) => b.date).sort()[0];
  if (first === undefined || first > daysBefore(today, 14)) return {};
  const days = lastDays(month, today, 14);
  const split = daysBefore(today, 7);
  const recent = sum(days.filter((b) => b.date >= split && b.date < today));
  const earlier = sum(days.filter((b) => b.date < split));
  return {
    requests: percentChange(recent.requests, earlier.requests),
    errors: pointChange(recent, earlier),
    spend: percentChange(recent.spend, earlier.spend),
  };
}

interface Figures {
  requests: number;
  errorRate: number;
  spend: number;
  tokens: number;
  /** Null when the week's own figures did not load. */
  kpis: AnalyticsKPIs | null;
}

/** One window for all five: the seven-day call, or the last 7 days of the month without it. */
function figuresOf(data: OverviewData, today: string): Figures {
  const kpis = data.week?.kpis ?? null;
  if (kpis !== null) {
    return {
      requests: kpis.total_requests,
      errorRate: kpis.error_rate,
      spend: kpis.estimated_cost_usd,
      tokens: kpis.total_tokens,
      kpis,
    };
  }
  const span = sum(lastDays(data.month?.buckets ?? [], today, 6));
  return {
    requests: span.requests,
    errorRate: rate(span),
    spend: span.spend,
    tokens: span.tokens,
    kpis,
  };
}

function metrics({ kpis, ...now }: Figures, changed: Changes): Metric[] {
  return [
    {
      id: 'requests',
      label: 'Requests',
      value: fmtNumCompact(now.requests),
      hint: changed.requests,
    },
    {
      id: 'errors',
      label: 'Error rate',
      value: `${(now.errorRate * 100).toFixed(1)}%`,
      hint: changed.errors,
    },
    kpis === null
      ? { id: 'latency', label: 'Latency', value: NOT_AVAILABLE }
      : {
          id: 'latency',
          label: 'Latency',
          value: fmtDuration(kpis.avg_latency_ms),
          hint: 'average',
        },
    { id: 'spend', label: 'Spend', value: fmtSpend(now.spend), hint: changed.spend },
    {
      id: 'tokens',
      label: 'Tokens',
      value: fmtNumCompact(now.tokens),
      ...(kpis !== null && { hint: `${Math.round(kpis.cache_hit_rate * 100)}% from cache` }),
    },
  ];
}

// ── States ────────────────────────────────────────────────────────────────────

function LoadError() {
  const router = useRouter();
  return (
    <Card>
      <Stack role="alert">
        <EmptyState
          bare
          icon="triangle-alert"
          title="Usage did not load"
          description="The model gateway did not answer."
          action={
            <Button variant="outline" onClick={() => router.refresh()}>
              Try again
            </Button>
          }
        />
      </Stack>
    </Card>
  );
}

function QuietWeek() {
  return (
    <Card>
      <EmptyState
        bare
        icon="line-chart"
        title="No requests in the last 7 days"
        description="Requests appear here once an agent or a person calls the gateway."
        action={
          <Button asChild variant="outline">
            <Link href={APP_ROUTES.modelGateway.analytics}>Open Analytics</Link>
          </Button>
        }
      />
    </Card>
  );
}

// ── Component ─────────────────────────────────────────────────────────────────

interface OverviewTabProps {
  models: ModelRow[];
  data: OverviewData | null;
  recentRecords: InferenceUsageRecord[];
}

export function OverviewTab({ models, data, recentRecords }: OverviewTabProps) {
  const today = dayIn(useNow(), data?.timeZone ?? 'UTC');
  const month = data?.month ?? null;
  const figures = data === null ? null : figuresOf(data, today);
  // Without requests nothing shows that the gateway works, so no status is given.
  const quiet = figures?.requests === 0;
  const degraded = (figures?.errorRate ?? 0) >= DEGRADED_FROM;
  // Without the month the charts draw the week they have.
  const chartDays = month === null ? 7 : 14;
  const charted = lastDays(month?.buckets ?? data?.week?.buckets ?? [], today, chartDays - 1);

  return (
    <Stack gap="comfortable">
      <PageHeader
        title="Overview"
        description="Health, traffic and spend of the model gateway in the last 7 days."
        {...(figures !== null &&
          !quiet && {
            status: (
              <StatusLabel status={degraded ? 'degraded' : 'healthy'}>
                {degraded
                  ? `Degraded: ${Math.round(figures.errorRate * 100)}% of requests failed`
                  : 'Operational'}
              </StatusLabel>
            ),
          })}
      />

      {figures === null ? (
        <LoadError />
      ) : quiet ? (
        <QuietWeek />
      ) : (
        <MetricStrip
          aria-label="Last 7 days"
          metrics={metrics(figures, changes(month?.buckets ?? [], today))}
        />
      )}

      {sum(charted).requests > 0 && <OverviewCharts buckets={charted} days={chartDays} />}

      {data !== null && (
        <Grid cols={{ base: 1, lg: 2 }} gap="comfortable">
          <TopModelsCard costByModel={month?.costByModel ?? null} />
          <RecentRequestsCard records={recentRecords} />
        </Grid>
      )}

      <ModelAvailability models={models} />
    </Stack>
  );
}
