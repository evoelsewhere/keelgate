'use client';

import { FactList } from '@keelgate/hades';
import type { AnalyticsBucket, AnalyticsKPIs } from '../../_types';
import { AnalyticsLineChart, type LineChartRow } from './analytics-line-chart';
import { fmtDuration, fmtMs } from './chart-format';
import { seriesStyle } from './chart-series';

const SERIES = [
  { key: 'p50', label: 'p50', style: seriesStyle(0) },
  { key: 'p95', label: 'p95', style: seriesStyle(1) },
  { key: 'p99', label: 'p99', style: seriesStyle(2) },
];

function toRows(buckets: AnalyticsBucket[]): LineChartRow[] {
  return buckets.map((b) => ({
    period: b.date,
    p50: b.p50_latency_ms,
    p95: b.p95_latency_ms,
    p99: b.p99_latency_ms,
  }));
}

export function AnalyticsLatencyChart({
  buckets,
  kpis,
}: {
  buckets: AnalyticsBucket[];
  kpis: AnalyticsKPIs;
}) {
  return (
    <AnalyticsLineChart
      title="Response time"
      data={toRows(buckets)}
      series={SERIES}
      formatValue={fmtMs}
      formatAxis={fmtDuration}
      axisWidth={44}
      aside={
        <FactList
          stacked
          facts={[
            { label: '95th percentile', value: fmtDuration(kpis.p95_latency_ms) },
            { label: '99th percentile', value: fmtDuration(kpis.p99_latency_ms) },
          ]}
        />
      }
    />
  );
}
