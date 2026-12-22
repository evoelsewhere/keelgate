'use client';

import type { AnalyticsGranularity } from '../../_types';
import type { FilledBucket } from '../../_utils/fill-days';
import { AnalyticsLineChart, type LineChartRow } from './analytics-line-chart';
import { fmtUsdAxis, fmtSpend, perPoint } from './chart-format';
import { seriesStyle } from './chart-series';

const SERIES = [{ key: 'estimatedCostUsd', label: 'Spend', style: seriesStyle(0) }];

function toRows(buckets: FilledBucket[]): LineChartRow[] {
  return buckets.map((b) => ({ period: b.date, estimatedCostUsd: b.estimated_cost_usd }));
}

export function AnalyticsSpendChart({
  buckets,
  granularity,
}: {
  buckets: FilledBucket[];
  granularity: AnalyticsGranularity;
}) {
  return (
    <AnalyticsLineChart
      title={`Spend ${perPoint(granularity)}`}
      data={toRows(buckets)}
      series={SERIES}
      formatValue={fmtSpend}
      formatAxis={fmtUsdAxis}
      axisWidth={52}
    />
  );
}
