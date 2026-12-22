'use client';

import type { AnalyticsBucket } from '../../_types';
import { AnalyticsLineChart, type LineChartRow } from './analytics-line-chart';
import { fmtCompact } from './chart-format';
import { seriesStyle } from './chart-series';

const SERIES = [
  { key: 'requests', label: 'Total', style: seriesStyle(0) },
  { key: 'successfulRequests', label: 'Successful', style: seriesStyle(1) },
  { key: 'failedRequests', label: 'Failed', style: seriesStyle(2) },
];

function toRows(buckets: AnalyticsBucket[]): LineChartRow[] {
  return buckets.map((b) => ({
    period: b.date,
    requests: b.requests,
    successfulRequests: b.successful_requests,
    failedRequests: b.failed_requests,
  }));
}

export function AnalyticsRequestsChart({ buckets }: { buckets: AnalyticsBucket[] }) {
  return (
    <AnalyticsLineChart
      title="Requests over time"
      description="Total, successful, and failed requests per period bucket"
      data={toRows(buckets)}
      series={SERIES}
      formatValue={fmtCompact}
      axisWidth={44}
    />
  );
}
