'use client';

/**
 * @tier 3 — model-gateway-scoped. The period of a usage page on one row: the dates shown on the
 * left, then the caller's filter, the period and the point size. On a phone the filter has its own
 * row and the two controls scroll sideways together. The chosen period is kept in the person's
 * preferences, so it needs the dashboard's `<PreferencesProvider>`.
 */
import { SegmentedControl, Stack, Text } from '@keelgate/hades';
import { ScrollRow, useIsWide, useNow, useTimeZone } from '@keelgate/components';
import { dayIn, daysBefore } from '@keelgate/lib/time-zone';
import { usePreferences } from '../../../_preferences/preferences-context';
import { toPeriod } from '../../../_preferences/period';
import type { PeriodPrefKey } from '../../../_preferences/period';
import type { AnalyticsDays, AnalyticsGranularity } from '../../_types';
import { granularityOptions } from '../../_utils/granularity';
import { fmtPeriodTick } from './chart-format';

export interface PeriodRowProps {
  days: AnalyticsDays;
  onSetDays: (days: AnalyticsDays) => void;
  /** The preference the chosen period is kept in. */
  prefKey: PeriodPrefKey;
  /** Left out where there is no chart, so no point size to choose. */
  granularity?: AnalyticsGranularity;
  onSetGranularity?: (granularity: AnalyticsGranularity) => void;
  /** A model or API key filter. */
  filter?: React.ReactNode;
}

const PERIODS = [
  { value: '7', label: '7d' },
  { value: '30', label: '30d' },
  { value: '90', label: '90d' },
];

const SIZE_LABEL: Record<AnalyticsGranularity, string> = {
  daily: 'Daily',
  weekly: 'Weekly',
  monthly: 'Monthly',
};

/** The days of the charts: whole days of the reader's time zone, today included. */
function dateRange(days: number, today: string): string {
  return `${fmtPeriodTick(daysBefore(today, days - 1))} to ${fmtPeriodTick(today)}`;
}

export function PeriodRow({
  days,
  onSetDays,
  prefKey,
  granularity,
  onSetGranularity,
  filter,
}: PeriodRowProps) {
  const { updatePreferences } = usePreferences();
  const range = dateRange(days, dayIn(useNow(), useTimeZone()));
  const sizes = granularityOptions(days);
  // Beside each other the dates and controls share a middle line; stacked, a left edge.
  const align = useIsWide() ? 'center' : 'start';

  function choose(value: string) {
    const next = Number(value) as AnalyticsDays;
    onSetDays(next);
    const section = prefKey === 'analytics.defaultPeriod' ? 'analytics' : 'myUsage';
    updatePreferences((prev) => ({ ...prev, [section]: { defaultPeriod: toPeriod(next) } }));
  }

  return (
    <Stack
      direction={{ base: 'vertical', md: 'horizontal' }}
      align={align}
      justify="between"
      gap="snug"
      wrap
    >
      <Text size="supporting" weight="emphasis">
        {range}
      </Text>
      <Stack
        direction={{ base: 'vertical', md: 'horizontal' }}
        align={align}
        gap="snug"
        maxWidth="full"
        minWidth="none"
      >
        {filter}
        <ScrollRow>
          <Stack direction="horizontal" gap="snug">
            <SegmentedControl
              aria-label="Period"
              value={String(days)}
              onChange={choose}
              options={PERIODS}
            />
            {granularity !== undefined && sizes.length > 1 && (
              <SegmentedControl
                aria-label="Granularity"
                value={granularity}
                onChange={(v) => onSetGranularity?.(v as AnalyticsGranularity)}
                options={sizes.map((value) => ({ value, label: SIZE_LABEL[value] }))}
              />
            )}
          </Stack>
        </ScrollRow>
      </Stack>
    </Stack>
  );
}
