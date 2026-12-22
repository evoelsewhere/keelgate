'use client';

import { useState } from 'react';
import { DAILY_TOKENS, type DailyTokenRow } from '../../_data/mock';
import { AnalyticsLineChart } from '../../_components/analytics/analytics-line-chart';
import { fmtCompact } from '../../_components/analytics/chart-format';
import { seriesStyle } from '../../_components/analytics/chart-series';
import { TableControls, type Granularity, type Period } from './table-controls';
import { aggregateByWeek, aggregateByMonth, filterByPeriod } from './utils/table-utils';

// ── Config ────────────────────────────────────────────────────────────────────

const SERIES = [
  { key: 'totalTokens', label: 'Total', style: seriesStyle(0) },
  { key: 'promptTokens', label: 'Prompt', style: seriesStyle(1) },
  { key: 'outputTokens', label: 'Output', style: seriesStyle(2) },
];

// ── Helpers ───────────────────────────────────────────────────────────────────

interface TokenPoint {
  period: string;
  totalTokens: number;
  promptTokens: number;
  outputTokens: number;
}

function buildPoints(
  data: DailyTokenRow[],
  granularity: Granularity,
  period: Period,
): TokenPoint[] {
  const filtered = filterByPeriod(data, period);
  if (granularity === 'daily')
    return filtered.map((r) => ({
      period: r.date,
      totalTokens: r.totalTokens,
      promptTokens: r.promptTokens,
      outputTokens: r.outputTokens,
    }));
  if (granularity === 'weekly')
    return aggregateByWeek(filtered, (rows) => ({
      totalTokens: rows.reduce((s, r) => s + r.totalTokens, 0),
      promptTokens: rows.reduce((s, r) => s + r.promptTokens, 0),
      outputTokens: rows.reduce((s, r) => s + r.outputTokens, 0),
    }));
  return aggregateByMonth(filtered, (rows) => ({
    totalTokens: rows.reduce((s, r) => s + r.totalTokens, 0),
    promptTokens: rows.reduce((s, r) => s + r.promptTokens, 0),
    outputTokens: rows.reduce((s, r) => s + r.outputTokens, 0),
  }));
}

// ── Component ─────────────────────────────────────────────────────────────────

export function TokensChart() {
  const [granularity, setGranularity] = useState<Granularity>('daily');
  const [period, setPeriod] = useState<Period>('30d');

  const data = buildPoints(DAILY_TOKENS, granularity, period);

  return (
    <AnalyticsLineChart
      title="Token usage over time"
      description="Prompt and output token consumption"
      data={data}
      series={SERIES}
      formatValue={fmtCompact}
      axisWidth={44}
      actions={
        <TableControls
          granularity={granularity}
          period={period}
          onGranularityChange={setGranularity}
          onPeriodChange={setPeriod}
        />
      }
    />
  );
}
