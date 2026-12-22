'use client';

import { useState } from 'react';
import { DAILY_REQUESTS, type DailyRequestRow } from '../../_data/mock';
import { AnalyticsLineChart } from '../../_components/analytics/analytics-line-chart';
import { fmtCompact } from '../../_components/analytics/chart-format';
import { seriesStyle } from '../../_components/analytics/chart-series';
import { TableControls, type Granularity, type Period } from './table-controls';
import { aggregateByWeek, aggregateByMonth, filterByPeriod } from './utils/table-utils';

// ── Config ────────────────────────────────────────────────────────────────────

const SERIES = [
  { key: 'total', label: 'Total', style: seriesStyle(0) },
  { key: 'successful', label: 'Successful', style: seriesStyle(1) },
  { key: 'errored', label: 'Errored', style: seriesStyle(2) },
];

// ── Helpers ───────────────────────────────────────────────────────────────────

interface RequestPoint {
  period: string;
  total: number;
  successful: number;
  errored: number;
}

function buildPoints(
  data: DailyRequestRow[],
  granularity: Granularity,
  period: Period,
): RequestPoint[] {
  const filtered = filterByPeriod(data, period);
  if (granularity === 'daily')
    return filtered.map((r) => ({
      period: r.date,
      total: r.total,
      successful: r.successful,
      errored: r.errored,
    }));
  if (granularity === 'weekly')
    return aggregateByWeek(filtered, (rows) => ({
      total: rows.reduce((s, r) => s + r.total, 0),
      successful: rows.reduce((s, r) => s + r.successful, 0),
      errored: rows.reduce((s, r) => s + r.errored, 0),
    }));
  return aggregateByMonth(filtered, (rows) => ({
    total: rows.reduce((s, r) => s + r.total, 0),
    successful: rows.reduce((s, r) => s + r.successful, 0),
    errored: rows.reduce((s, r) => s + r.errored, 0),
  }));
}

// ── Component ─────────────────────────────────────────────────────────────────

export function RequestsChart() {
  const [granularity, setGranularity] = useState<Granularity>('weekly');
  const [period, setPeriod] = useState<Period>('30d');

  const data = buildPoints(DAILY_REQUESTS, granularity, period);

  return (
    <AnalyticsLineChart
      title="Requests over time"
      description="Total, successful, and errored requests"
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
