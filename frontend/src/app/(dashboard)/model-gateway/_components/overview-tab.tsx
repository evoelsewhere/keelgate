'use client';

import { Grid, Stack, StatusDot, Text } from '@keelgate/hades';
import type { IconName } from '@keelgate/hades';
import { fmtBudget, fmtNumCompact } from '@keelgate/utils';
import type {
  AnalyticsBucket,
  AnalyticsCostByModel,
  AnalyticsKPIs,
  InferenceUsageRecord,
  ModelRow,
} from '../_types';
import { GatewayPageHeader } from './gateway-page-header';
import { GatewayStatTile } from './gateway-stat-tile';
import { ModelHealthCard, RecentRequestsCard, TopModelsCard } from './overview-cards';
import { OverviewTrafficChart } from './overview-traffic-chart';
import { StatusLabel } from './status-label';

// ── Overview data shape ───────────────────────────────────────────────────────

export interface OverviewData {
  kpis: AnalyticsKPIs;
  buckets: AnalyticsBucket[]; // 30 daily buckets (fetched with days=30)
  costByModel: AnalyticsCostByModel[];
}

// ── Helpers ───────────────────────────────────────────────────────────────────

function fmtPercent(n: number): string {
  return `${n.toFixed(1)}%`;
}

function bucketSum(buckets: AnalyticsBucket[], key: keyof AnalyticsBucket): number {
  return buckets.reduce((s, b) => s + (b[key] as number), 0);
}

function pctDelta(curr: number, prev: number): number {
  return prev > 0 ? ((curr - prev) / prev) * 100 : 0;
}

// ── KPI tile ──────────────────────────────────────────────────────────────────

interface KpiTileProps {
  icon: IconName;
  label: string;
  value: string;
  /** Change against the prior period, in percent. Left out for a figure with no comparison. */
  deltaPercent?: number;
  /** Up is worse, as for spend and error rate. */
  positiveIsBad?: boolean;
}

/**
 * One figure, the way it moved, and nothing else. The direction is a small dot and a sign; the
 * dot is green for a change that helps and amber for one that does not.
 */
function KpiTile({ icon, label, value, deltaPercent, positiveIsBad = false }: KpiTileProps) {
  const rising = (deltaPercent ?? 0) > 0;
  const flat = deltaPercent === undefined || Math.abs(deltaPercent) < 0.05;
  const good = rising !== positiveIsBad;

  return (
    <GatewayStatTile icon={icon} label={label} value={value}>
      {deltaPercent === undefined ? null : (
        <Stack direction="horizontal" align="center" gap="snug" wrap>
          <StatusDot
            status={flat ? 'muted' : good ? 'healthy' : 'degraded'}
            size="sm"
            aria-hidden
          />
          <Text size="caption" mono tabular>
            {flat ? '0.0%' : `${rising ? '+' : '−'}${fmtPercent(Math.abs(deltaPercent))}`}
          </Text>
          <Text size="caption" color="subtle">
            vs prior 7 days
          </Text>
        </Stack>
      )}
    </GatewayStatTile>
  );
}

// ── Main Component ────────────────────────────────────────────────────────────

interface OverviewTabProps {
  models: ModelRow[];
  data: OverviewData | null;
  recentRecords: InferenceUsageRecord[];
}

export function OverviewTab({ models, data, recentRecords }: OverviewTabProps) {
  const curr7 = data?.buckets.slice(-7) ?? [];
  const prev7 = data?.buckets.slice(-14, -7) ?? [];

  const currRequests = bucketSum(curr7, 'requests');
  const prevRequests = bucketSum(prev7, 'requests');
  const tokens = (buckets: AnalyticsBucket[]) =>
    bucketSum(buckets, 'prompt_tokens') +
    bucketSum(buckets, 'completion_tokens') +
    bucketSum(buckets, 'cache_read_tokens');
  const currTokens = tokens(curr7);
  const prevTokens = tokens(prev7);
  const currCost = bucketSum(curr7, 'estimated_cost_usd');
  const prevCost = bucketSum(prev7, 'estimated_cost_usd');
  const currErrors = bucketSum(curr7, 'failed_requests');
  const prevErrors = bucketSum(prev7, 'failed_requests');
  const currErrorRate = currRequests > 0 ? (currErrors / currRequests) * 100 : 0;
  const prevErrorRate = prevRequests > 0 ? (prevErrors / prevRequests) * 100 : 0;

  const isOperational = data === null || (data.kpis.error_rate ?? 0) < 0.1;
  const delta = (curr: number, prev: number) => (data ? pctDelta(curr, prev) : undefined);

  return (
    <Stack gap="comfortable">
      <GatewayPageHeader
        title="Overview"
        description="Traffic, spend and availability across the model gateway."
        badge={
          <StatusLabel status={isOperational ? 'healthy' : 'degraded'}>
            {isOperational ? 'Operational' : 'Degraded'}
          </StatusLabel>
        }
      />

      <Grid cols={{ base: 2, lg: 3 }} gap="snug">
        <KpiTile
          icon="activity"
          label="Requests"
          value={data ? fmtNumCompact(currRequests) : '—'}
          deltaPercent={delta(currRequests, prevRequests)}
        />
        <KpiTile
          icon="dollar-sign"
          label="Spend"
          value={data ? fmtBudget(currCost) : '—'}
          deltaPercent={delta(currCost, prevCost)}
          positiveIsBad
        />
        <KpiTile
          icon="alert-circle"
          label="Error rate"
          value={data ? fmtPercent(currErrorRate) : '—'}
          deltaPercent={delta(currErrorRate, prevErrorRate)}
          positiveIsBad
        />
        <KpiTile
          icon="clock"
          label="Avg latency"
          value={data ? `${Math.round(data.kpis.avg_latency_ms)}ms` : '—'}
        />
        <KpiTile
          icon="zap"
          label="Tokens"
          value={data ? fmtNumCompact(currTokens) : '—'}
          deltaPercent={delta(currTokens, prevTokens)}
        />
        <KpiTile
          icon="hard-drive"
          label="Cache hit rate"
          value={data ? fmtPercent((data.kpis.cache_hit_rate ?? 0) * 100) : '—'}
        />
      </Grid>

      <OverviewTrafficChart buckets={data?.buckets.slice(-14) ?? []} />

      <Grid cols={{ base: 1, xl: 3 }} gap="comfortable">
        <ModelHealthCard models={models} />
        <TopModelsCard costByModel={data?.costByModel ?? []} />
        <RecentRequestsCard records={recentRecords} />
      </Grid>
    </Stack>
  );
}
