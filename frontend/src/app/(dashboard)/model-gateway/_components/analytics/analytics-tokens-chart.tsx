'use client';

import type { AnalyticsBucket } from '../../_types';
import { AnalyticsLineChart, type LineChartRow } from './analytics-line-chart';
import { fmtCompact } from './chart-format';
import { seriesStyle } from './chart-series';

const SERIES = [
  { key: 'promptTokens', label: 'Prompt', style: seriesStyle(0) },
  { key: 'completionTokens', label: 'Completion', style: seriesStyle(1) },
  { key: 'cacheReadTokens', label: 'Cache read', style: seriesStyle(2) },
  { key: 'cacheCreationTokens', label: 'Cache write', style: seriesStyle(3) },
];

function toRows(buckets: AnalyticsBucket[]): LineChartRow[] {
  return buckets.map((b) => ({
    period: b.date,
    promptTokens: b.prompt_tokens,
    completionTokens: b.completion_tokens,
    cacheReadTokens: b.cache_read_tokens,
    cacheCreationTokens: b.cache_creation_tokens,
  }));
}

export function AnalyticsTokensChart({ buckets }: { buckets: AnalyticsBucket[] }) {
  return (
    <AnalyticsLineChart
      title="Token usage over time"
      description="Prompt, completion, and cache token consumption"
      data={toRows(buckets)}
      series={SERIES}
      formatValue={fmtCompact}
      axisWidth={44}
    />
  );
}
