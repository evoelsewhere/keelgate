'use client';

import type { AnalyticsBucket } from '../../_types';
import { AnalyticsLineChart, type LineChartRow } from './analytics-line-chart';
import { fmtUsdAxis, fmtSpend } from './chart-format';
import { seriesStyle } from './chart-series';

const SERIES = [{ key: 'estimatedCostUsd', label: 'Cost (USD)', style: seriesStyle(0) }];

function toRows(buckets: AnalyticsBucket[]): LineChartRow[] {
  return buckets.map((b) => ({ period: b.date, estimatedCostUsd: b.estimated_cost_usd }));
}

export function AnalyticsSpendChart({ buckets }: { buckets: AnalyticsBucket[] }) {
  return (
    <AnalyticsLineChart
      title="Spend over time"
      description="Estimated USD cost per period bucket"
      data={toRows(buckets)}
      series={SERIES}
      formatValue={fmtSpend}
      formatAxis={fmtUsdAxis}
      axisWidth={52}
    />
  );
}
