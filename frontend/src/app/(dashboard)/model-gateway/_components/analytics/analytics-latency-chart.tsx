'use client';

import type { AnalyticsBucket } from '../../_types';
import { AnalyticsLineChart, type LineChartRow } from './analytics-line-chart';
import { fmtMs } from './chart-format';
import { seriesStyle } from './chart-series';

const SERIES = [
  { key: 'p50LatencyMs', label: 'P50', style: seriesStyle(0) },
  { key: 'p95LatencyMs', label: 'P95', style: seriesStyle(1) },
  { key: 'p99LatencyMs', label: 'P99', style: seriesStyle(2) },
];

function toRows(buckets: AnalyticsBucket[]): LineChartRow[] {
  return buckets.map((b) => ({
    period: b.date,
    p50LatencyMs: b.p50_latency_ms,
    p95LatencyMs: b.p95_latency_ms,
    p99LatencyMs: b.p99_latency_ms,
  }));
}

export function AnalyticsLatencyChart({ buckets }: { buckets: AnalyticsBucket[] }) {
  return (
    <AnalyticsLineChart
      title="Latency distribution"
      description="P50, P95, and P99 request latency per period bucket"
      data={toRows(buckets)}
      series={SERIES}
      formatValue={fmtMs}
      axisWidth={52}
    />
  );
}
