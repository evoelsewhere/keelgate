'use client';

import { useState } from 'react';
import { DAILY_SPEND, type DailySpendRow } from '../../_data/mock';
import { AnalyticsLineChart } from '../../_components/analytics/analytics-line-chart';
import { fmtUsdAxis, fmtSpend } from '../../_components/analytics/chart-format';
import { seriesStyle } from '../../_components/analytics/chart-series';
import { TableControls, type Granularity, type Period } from './table-controls';
import { aggregateByWeek, aggregateByMonth, filterByPeriod } from './utils/table-utils';

// ── Config ────────────────────────────────────────────────────────────────────

const SERIES = [
  { key: 'totalUsd', label: 'Total', style: seriesStyle(0) },
  { key: 'promptUsd', label: 'Prompt', style: seriesStyle(1) },
  { key: 'outputUsd', label: 'Output', style: seriesStyle(2) },
];

// ── Helpers ───────────────────────────────────────────────────────────────────

interface SpendPoint {
  period: string;
  totalUsd: number;
  promptUsd: number;
  outputUsd: number;
}

function buildPoints(
  data: DailySpendRow[],
  granularity: Granularity,
  period: Period,
): SpendPoint[] {
  const filtered = filterByPeriod(data, period);
  if (granularity === 'daily')
    return filtered.map((r) => ({
      period: r.date,
      totalUsd: r.totalUsd,
      promptUsd: r.promptUsd,
      outputUsd: r.outputUsd,
    }));
  if (granularity === 'weekly')
    return aggregateByWeek(filtered, (rows) => ({
      totalUsd: rows.reduce((s, r) => s + r.totalUsd, 0),
      promptUsd: rows.reduce((s, r) => s + r.promptUsd, 0),
      outputUsd: rows.reduce((s, r) => s + r.outputUsd, 0),
    }));
  return aggregateByMonth(filtered, (rows) => ({
    totalUsd: rows.reduce((s, r) => s + r.totalUsd, 0),
    promptUsd: rows.reduce((s, r) => s + r.promptUsd, 0),
    outputUsd: rows.reduce((s, r) => s + r.outputUsd, 0),
  }));
}

// ── Component ─────────────────────────────────────────────────────────────────

export function SpendChart() {
  const [granularity, setGranularity] = useState<Granularity>('daily');
  const [period, setPeriod] = useState<Period>('30d');

  const data = buildPoints(DAILY_SPEND, granularity, period);

  return (
    <AnalyticsLineChart
      title="Spend over time"
      description="USD cost broken down by prompt and output tokens"
      data={data}
      series={SERIES}
      formatValue={fmtSpend}
      formatAxis={fmtUsdAxis}
      axisWidth={52}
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
