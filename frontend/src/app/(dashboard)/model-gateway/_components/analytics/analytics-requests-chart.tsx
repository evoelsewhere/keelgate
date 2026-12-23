'use client';

import type { AnalyticsGranularity } from '../../_types';
import type { FilledBucket } from '../../_utils/fill-days';
import { AnalyticsLineChart, type LineChartRow } from './analytics-line-chart';
import { fmtCompact, perPoint } from './chart-format';
import { seriesStyle } from './chart-series';

const COUNTS = {
  requests: { title: 'Requests', label: 'Requests' },
  failed_requests: { title: 'Failed requests', label: 'Failed requests' },
} as const;

/** One count per point. Failed requests have a chart of their own: their line is flat beside all. */
export function AnalyticsRequestsChart({
  buckets,
  granularity,
  count = 'requests',
}: {
  buckets: FilledBucket[];
  granularity: AnalyticsGranularity;
  count?: keyof typeof COUNTS;
}) {
  const rows: LineChartRow[] = buckets.map((b) => ({ period: b.date, value: b[count] }));
  return (
    <AnalyticsLineChart
      title={`${COUNTS[count].title} ${perPoint(granularity)}`}
      data={rows}
      series={[{ key: 'value', label: COUNTS[count].label, style: seriesStyle(0) }]}
      formatValue={fmtCompact}
      allowDecimals={false}
      axisWidth={44}
    />
  );
}
