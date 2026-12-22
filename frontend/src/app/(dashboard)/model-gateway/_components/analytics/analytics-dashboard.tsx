'use client';

import { Card, CardContent, CardHeader, EmptyState, Grid, Skeleton, Stack } from '@keelgate/hades';
import { PageHeader } from '@keelgate/components';
import type { AnalyticsDays, AnalyticsGranularity, AnalyticsResponse } from '../../_types';
import type { AnalyticsLoadStatus } from '../../_hooks/use-analytics';
import type { PeriodPrefKey } from '../../../_preferences/period';
import { AnalyticsKPICards } from './analytics-kpi-cards';
import { AnalyticsSpendChart } from './analytics-spend-chart';
import { AnalyticsTokensChart } from './analytics-tokens-chart';
import { AnalyticsRequestsChart } from './analytics-requests-chart';
import { AnalyticsCostByModelChart } from './analytics-cost-by-model-chart';
import { AnalyticsLatencyChart } from './analytics-latency-chart';
import { AnalyticsPeriodControls } from './analytics-period-controls';
import { AnalyticsTokensByModelChart } from './analytics-tokens-by-model-chart';
import { StatusNotice } from './status-notice';

// ── Types ─────────────────────────────────────────────────────────────────────

export interface AnalyticsDashboardProps {
  /** The page heading; leave it out when the page renders its own above tabs. */
  title?: string;
  description?: string;
  data: AnalyticsResponse | null;
  status: AnalyticsLoadStatus;
  error: string | null;
  days: AnalyticsDays;
  granularity: AnalyticsGranularity;
  periodPrefKey: PeriodPrefKey;
  onSetDays: (d: AnalyticsDays) => void;
  onSetGranularity: (g: AnalyticsGranularity) => void;
  /** Optional filter controls rendered beside the period controls (above them on a narrow screen). */
  filterSlot?: React.ReactNode;
}

// ── Loading ───────────────────────────────────────────────────────────────────

/** The shape of the dashboard while its first data loads: four figures, then a chart. */
function DashboardSkeleton() {
  return (
    <Stack gap="comfortable" role="status" aria-label="Loading usage">
      <Grid cols={{ base: 1, sm: 2, lg: 4 }} gap="comfortable">
        {Array.from({ length: 4 }).map((_, i) => (
          <Card key={i} column inset>
            <CardContent padded compact>
              <Stack gap="snug">
                <Skeleton shape="line" width="half" size="xs" />
                <Skeleton shape="line" width="third" size="lg" />
                <Skeleton shape="line" width="two-thirds" size="xs" />
              </Stack>
            </CardContent>
          </Card>
        ))}
      </Grid>
      <Card column inset>
        <CardHeader compact>
          <Skeleton shape="line" width="third" size="xs" />
        </CardHeader>
        <CardContent>
          <Skeleton shape="block" width="full" size="xl" />
        </CardContent>
      </Card>
    </Stack>
  );
}

// ── Component ─────────────────────────────────────────────────────────────────

export function AnalyticsDashboard({
  title,
  description,
  data,
  status,
  error,
  days,
  granularity,
  periodPrefKey,
  onSetDays,
  onSetGranularity,
  filterSlot,
}: AnalyticsDashboardProps) {
  const buckets = data?.buckets ?? [];
  const costByModel = data?.cost_by_model ?? [];
  const tokensByModel = data?.tokens_by_model ?? [];
  const loading = status === 'loading';

  return (
    <Stack direction="vertical" gap="comfortable">
      {title && <PageHeader title={title} description={description} />}

      {/* Controls: the filter on the left, the period on the right; stacked on a narrow screen. */}
      <Stack
        direction={{ base: 'vertical', md: 'horizontal' }}
        align="start"
        justify="between"
        gap="snug"
        wrap
      >
        {filterSlot ?? <Stack />}
        <AnalyticsPeriodControls
          days={days}
          granularity={granularity}
          periodPrefKey={periodPrefKey}
          onSetDays={onSetDays}
          onSetGranularity={onSetGranularity}
          loading={loading}
        />
      </Stack>

      {error && <StatusNotice tone="error">{error}</StatusNotice>}

      {loading && !data && <DashboardSkeleton />}

      {/* Data area: dims and stops taking clicks while it reloads. */}
      {data && (
        <Stack direction="vertical" gap="comfortable" disabled={loading}>
          {/* A quiet period is one empty state, not four cards of zeros. */}
          {(buckets.length > 0 || data.kpis.total_requests > 0) && (
            <AnalyticsKPICards kpis={data.kpis} />
          )}

          {!error && buckets.length === 0 && (
            <EmptyState
              icon="line-chart"
              title="No inference activity yet for this period"
              description="Data will appear here once requests are made through the gateway."
            />
          )}

          {buckets.length > 0 && (
            <>
              <Grid cols={{ base: 1, lg: 2 }} gap="comfortable">
                <AnalyticsSpendChart buckets={buckets} />
                <AnalyticsTokensChart buckets={buckets} />
              </Grid>

              <AnalyticsRequestsChart buckets={buckets} />

              {tokensByModel.length > 0 && (
                <AnalyticsTokensByModelChart tokensByModel={tokensByModel} />
              )}

              <Grid cols={{ base: 1, lg: 2 }} gap="comfortable">
                <AnalyticsCostByModelChart costByModel={costByModel} />
                <AnalyticsLatencyChart buckets={buckets} />
              </Grid>
            </>
          )}
        </Stack>
      )}
    </Stack>
  );
}
