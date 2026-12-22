'use client';

import { Button, Stack, Text } from '@keelgate/hades';
import { PeriodSelector } from './period-selector';
import type { PeriodPrefKey } from '../../../_preferences/period';
import type { AnalyticsDays, AnalyticsGranularity } from '../../_types';

// ── Types ─────────────────────────────────────────────────────────────────────

interface AnalyticsPeriodControlsProps {
  days: AnalyticsDays;
  granularity: AnalyticsGranularity;
  periodPrefKey: PeriodPrefKey;
  onSetDays: (d: AnalyticsDays) => void;
  onSetGranularity: (g: AnalyticsGranularity) => void;
  loading?: boolean;
}

// ── Helpers ───────────────────────────────────────────────────────────────────

const GRANULARITY_OPTIONS: { value: AnalyticsGranularity; label: string }[] = [
  { value: 'daily', label: 'Daily' },
  { value: 'weekly', label: 'Weekly' },
  { value: 'monthly', label: 'Monthly' },
];

const MONTH_ABBR = [
  'Jan',
  'Feb',
  'Mar',
  'Apr',
  'May',
  'Jun',
  'Jul',
  'Aug',
  'Sep',
  'Oct',
  'Nov',
  'Dec',
];

function formatDate(d: Date): string {
  return `${MONTH_ABBR[d.getMonth()]} ${d.getDate()}`;
}

function computeDateRange(days: number): string {
  const now = new Date();
  const from = new Date(now);
  from.setDate(from.getDate() - days);
  return `${formatDate(from)} – ${formatDate(now)}`;
}

// ── Component ─────────────────────────────────────────────────────────────────

/**
 * The period and bucket size of a usage page: the date range being shown, then 7/30/90 days and
 * daily/weekly/monthly. The buttons are 40px tall below the `lg` breakpoint (a touch target) and
 * wrap onto further rows when the width runs out.
 */
export function AnalyticsPeriodControls({
  days,
  granularity,
  periodPrefKey,
  onSetDays,
  onSetGranularity,
  loading = false,
}: AnalyticsPeriodControlsProps) {
  return (
    <Stack direction="horizontal" align="center" wrap gap="snug">
      <Text size="caption" color="subtle">
        {computeDateRange(days)}
      </Text>
      <PeriodSelector prefKey={periodPrefKey} value={days} onChange={onSetDays} loading={loading} />
      <Stack direction="horizontal" gap="tight" role="group" aria-label="Granularity">
        {GRANULARITY_OPTIONS.map(({ value, label }) => (
          <Button
            key={value}
            variant={granularity === value ? 'accent-outline' : 'outline'}
            size="sm"
            responsiveSize="lg"
            aria-pressed={granularity === value}
            disabled={loading}
            onClick={() => onSetGranularity(value)}
          >
            {label}
          </Button>
        ))}
      </Stack>
    </Stack>
  );
}
