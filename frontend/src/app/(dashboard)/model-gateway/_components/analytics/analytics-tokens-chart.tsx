'use client';

import { FactList } from '@keelgate/hades';
import { fmtNumCompact } from '@keelgate/utils';
import type { AnalyticsGranularity, AnalyticsKPIs } from '../../_types';
import type { FilledBucket } from '../../_utils/fill-days';
import { AnalyticsLineChart, type LineChartRow } from './analytics-line-chart';
import { fmtCompact, perPoint } from './chart-format';
import { seriesStyle } from './chart-series';

const SERIES = [
  { key: 'promptTokens', label: 'Input', style: seriesStyle(0) },
  { key: 'completionTokens', label: 'Output', style: seriesStyle(1) },
  { key: 'cacheReadTokens', label: 'Cache read', style: seriesStyle(2) },
  { key: 'cacheCreationTokens', label: 'Cache write', style: seriesStyle(3) },
];

function toRows(buckets: FilledBucket[]): LineChartRow[] {
  return buckets.map((b) => ({
    period: b.date,
    promptTokens: b.prompt_tokens,
    completionTokens: b.completion_tokens,
    cacheReadTokens: b.cache_read_tokens,
    cacheCreationTokens: b.cache_creation_tokens,
  }));
}

export function AnalyticsTokensChart({
  buckets,
  granularity,
  kpis,
}: {
  buckets: FilledBucket[];
  granularity: AnalyticsGranularity;
  kpis: AnalyticsKPIs;
}) {
  return (
    <AnalyticsLineChart
      title={`Tokens ${perPoint(granularity)}`}
      data={toRows(buckets)}
      series={SERIES}
      formatValue={fmtCompact}
      allowDecimals={false}
      axisWidth={44}
      aside={
        <FactList
          facts={[
            { label: 'Input', value: fmtNumCompact(kpis.prompt_tokens) },
            { label: 'Output', value: fmtNumCompact(kpis.completion_tokens) },
            { label: 'Cache read', value: fmtNumCompact(kpis.cache_read_tokens) },
            { label: 'Cache write', value: fmtNumCompact(kpis.cache_creation_tokens) },
          ]}
        />
      }
    />
  );
}
