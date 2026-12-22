'use client';

/** @tier 3 — agents-scoped. The period the figures under it cover, and the control that changes it. */

import { SegmentedControl, Stack, Text } from '@keelgate/hades';
import { PERIOD_OPTIONS, PERIOD_TEXT, isPeriod } from '../_lib/spend';
import type { Period } from '../_lib/spend';

export function PeriodRow({
  period,
  onChange,
}: {
  period: Period;
  onChange: (period: Period) => void;
}) {
  const text = PERIOD_TEXT[period].text;
  return (
    <Stack direction="horizontal" align="center" justify="between" gap="snug" wrap>
      <Text size="supporting" weight="emphasis">
        {`${text.charAt(0).toUpperCase()}${text.slice(1)}`}
      </Text>
      <SegmentedControl
        aria-label="Period"
        value={period}
        onChange={(value) => isPeriod(value) && onChange(value)}
        options={PERIOD_OPTIONS}
      />
    </Stack>
  );
}
