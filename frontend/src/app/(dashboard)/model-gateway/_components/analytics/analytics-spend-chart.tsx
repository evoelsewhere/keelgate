'use client';

import type { AnalyticsBucket, AnalyticsGranularity } from '../../_types';
import { AnalyticsLineChart, type LineChartRow } from './analytics-line-chart';
import { fmtUsdAxis, fmtSpend, perPoint } from './chart-format';
import { seriesStyle } from './chart-series';

const SERIES = [{ key: 'estimatedCostUsd', label: 'Spend', style: seriesStyle(0) }];

function toRows(buckets: AnalyticsBucket[]): LineChartRow[] {
  return buckets.map((b) => ({ period: b.date, estimatedCostUsd: b.estimated_cost_usd }));
}

export function AnalyticsSpendChart({
  buckets,
  granularity,
}: {
  buckets: AnalyticsBucket[];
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
