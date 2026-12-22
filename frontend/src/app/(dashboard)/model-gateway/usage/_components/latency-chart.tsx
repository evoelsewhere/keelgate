'use client';

import { useState } from 'react';
import { Button, Stack } from '@keelgate/hades';
import { DAILY_LATENCY } from '../../_data/mock';
import { AnalyticsLineChart } from '../../_components/analytics/analytics-line-chart';
import { fmtMs } from '../../_components/analytics/chart-format';
import { seriesStyle } from '../../_components/analytics/chart-series';
import { type Period } from './table-controls';
import { filterByPeriod } from './utils/table-utils';

// ── Config ────────────────────────────────────────────────────────────────────

const SERIES = [
  { key: 'p50', label: 'P50', style: seriesStyle(0) },
  { key: 'p95', label: 'P95', style: seriesStyle(1) },
  { key: 'p99', label: 'P99', style: seriesStyle(2) },
];

const PERIODS: { value: Period; label: string }[] = [
  { value: '7d', label: '7d' },
  { value: '14d', label: '14d' },
];

// ── Component ─────────────────────────────────────────────────────────────────

export function LatencyChart() {
  const [period, setPeriod] = useState<Period>('14d');

  const data = filterByPeriod(DAILY_LATENCY, period).map((row) => ({ ...row, period: row.date }));

  return (
    <AnalyticsLineChart
      title="Latency distribution"
      description="P50, P95, and P99 request latency (daily)"
      data={data}
      series={SERIES}
      formatValue={fmtMs}
      axisWidth={52}
      actions={
        <Stack direction="horizontal" gap="tight" role="group" aria-label="Period">
          {PERIODS.map(({ value, label }) => (
            <Button
              key={value}
              variant={period === value ? 'accent-outline' : 'outline'}
              size="sm"
              responsiveSize="lg"
              aria-pressed={period === value}
              onClick={() => setPeriod(value)}
            >
              {label}
            </Button>
          ))}
        </Stack>
      }
    />
  );
}
