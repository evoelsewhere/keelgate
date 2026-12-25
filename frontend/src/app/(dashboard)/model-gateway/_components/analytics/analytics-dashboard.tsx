'use client';

/**
 * @tier 3 — model-gateway-scoped. The usage of a tenant, a principal or the person: the period, one
 * strip of figures and the charts, each answering one question.
 */
import { Button, Card, EmptyState, Grid, MetricStrip, Stack } from '@keelgate/hades';
import { useNow } from '@keelgate/components';
import type { Metric } from '@keelgate/hades';
import type { AnalyticsDays, AnalyticsGranularity, AnalyticsResponse } from '../../_types';
import type { AnalyticsLoadStatus } from '../../_hooks/use-analytics';
import type { PeriodPrefKey } from '../../../_preferences/period';
import { dayIn, daysBefore } from '@keelgate/lib/time-zone';
import { fillDays } from '../../_utils/fill-days';
import { AnalyticsSpendChart } from './analytics-spend-chart';
import { AnalyticsTokensChart } from './analytics-tokens-chart';
import { AnalyticsRequestsChart } from './analytics-requests-chart';
import { AnalyticsCostByModelChart } from './analytics-cost-by-model-chart';
import { AnalyticsLatencyChart } from './analytics-latency-chart';
import { AnalyticsTokensByModelChart } from './analytics-tokens-by-model-chart';
import { PeriodRow } from './period-row';
import { usageMetrics } from './usage-figures';
import { UsageSkeleton } from './usage-skeletons';

// ── Types ─────────────────────────────────────────────────────────────────────

export interface AnalyticsDashboardProps {
  data: AnalyticsResponse | null;
  status: AnalyticsLoadStatus;
  error: string | null;
  days: AnalyticsDays;
  granularity: AnalyticsGranularity;
  periodPrefKey: PeriodPrefKey;
  onSetDays: (d: AnalyticsDays) => void;
  onSetGranularity: (g: AnalyticsGranularity) => void;
  /** Loads the same period again after a failure. */
  onRetry?: () => void;
  /** A model or API key filter, beside the period controls (above them on a phone). */
  filterSlot?: React.ReactNode;
  /** Changes which figures the strip holds, where a page has one of its own. */
  figures?: (usage: Metric[]) => Metric[];
}

/** The longest period there is, offered when a shorter one holds nothing. */
const LONGEST: AnalyticsDays = 90;

// ── States ────────────────────────────────────────────────────────────────────

function LoadError({ message, onRetry }: { message: string; onRetry?: () => void }) {
  return (
    <Card>
      <Stack role="alert">
        <EmptyState
          bare
          icon="triangle-alert"
          title="Usage did not load"
          description={message}
          action={
            onRetry === undefined ? undefined : (
              <Button variant="outline" onClick={onRetry}>
                Try again
              </Button>
            )
          }
        />
      </Stack>
    </Card>
  );
}

function QuietPeriod({ days, onSetDays }: { days: number; onSetDays: (d: AnalyticsDays) => void }) {
  return (
    <Card>
      <EmptyState
        bare
        icon="line-chart"
        title={`No requests in the last ${days} days`}
        description="Requests appear here once an agent or a person calls the gateway."
        action={
          days < LONGEST ? (
            <Button variant="outline" onClick={() => onSetDays(LONGEST)}>
              Show {LONGEST} days
            </Button>
          ) : undefined
        }
      />
    </Card>
  );
}

// ── Charts ────────────────────────────────────────────────────────────────────

function UsageCharts({ data }: { data: AnalyticsResponse }) {
  const { granularity, kpis, tokens_by_model: tokensByModel } = data;
  const today = dayIn(useNow(), data.time_zone);
  // Every day of the period: the gateway sends none for a day without requests.
  const buckets = fillDays(
    data.buckets,
    daysBefore(today, data.period_days - 1),
    today,
    granularity,
  );
  return (
    <>
      <AnalyticsSpendChart buckets={buckets} granularity={granularity} />
      <Grid cols={{ base: 1, lg: 2 }} gap="comfortable">
        <AnalyticsCostByModelChart costByModel={data.cost_by_model} />
        {tokensByModel.length > 0 && (
          <AnalyticsTokensByModelChart
            tokensByModel={tokensByModel}
            periods={buckets.map((b) => b.date)}
          />
        )}
      </Grid>
      <AnalyticsTokensChart buckets={buckets} granularity={granularity} kpis={kpis} />
      <Grid cols={{ base: 1, lg: 2 }} gap="comfortable">
        <AnalyticsRequestsChart buckets={buckets} granularity={granularity} />
        <AnalyticsRequestsChart
          buckets={buckets}
          granularity={granularity}
          count="failed_requests"
        />
      </Grid>
      <AnalyticsLatencyChart buckets={buckets} kpis={kpis} />
    </>
  );
}

// ── Component ─────────────────────────────────────────────────────────────────

export function AnalyticsDashboard({
  data,
  status,
  error,
  days,
  granularity,
  periodPrefKey,
  onSetDays,
  onSetGranularity,
  onRetry,
  filterSlot,
  figures = (usage) => usage,
}: AnalyticsDashboardProps) {
  const loading = status === 'loading';
  const quiet = data !== null && data.kpis.total_requests === 0;

  return (
    <Stack direction="vertical" gap="comfortable">
      <PeriodRow
        days={days}
        onSetDays={onSetDays}
        prefKey={periodPrefKey}
        granularity={granularity}
        onSetGranularity={onSetGranularity}
        filter={filterSlot}
      />

      {error && <LoadError message={error} {...(onRetry !== undefined && { onRetry })} />}

      {loading && !data && <UsageSkeleton />}

      {/* Data area: dims and stops taking clicks while it reloads. */}
      {data && (
        <Stack direction="vertical" gap="comfortable" disabled={loading}>
          {quiet ? (
            // A quiet period is one empty state, not a strip of zeros.
            !error && <QuietPeriod days={data.period_days} onSetDays={onSetDays} />
          ) : (
            <>
              <MetricStrip aria-label="Usage figures" metrics={figures(usageMetrics(data))} />
              {data.buckets.length > 0 && <UsageCharts data={data} />}
            </>
          )}
        </Stack>
      )}
    </Stack>
  );
}
