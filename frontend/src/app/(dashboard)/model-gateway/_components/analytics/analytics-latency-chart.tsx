'use client';

import { FactList } from '@keelgate/hades';
import type { AnalyticsKPIs } from '../../_types';
import type { FilledBucket } from '../../_utils/fill-days';
import { AnalyticsLineChart, type LineChartRow } from './analytics-line-chart';
import { fmtDuration, fmtDurationAxis, fmtMs } from './chart-format';
import { seriesStyle } from './chart-series';

const SERIES = [
  { key: 'p50', label: 'p50', style: seriesStyle(0) },
  { key: 'p95', label: 'p95', style: seriesStyle(1) },
  { key: 'p99', label: 'p99', style: seriesStyle(2) },
];

function toRows(buckets: FilledBucket[]): LineChartRow[] {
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
  buckets: FilledBucket[];
  kpis: AnalyticsKPIs;
}) {
  return (
    <AnalyticsLineChart
      title="Response time"
      data={toRows(buckets)}
      series={SERIES}
      formatValue={fmtMs}
      formatAxis={fmtDurationAxis}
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
