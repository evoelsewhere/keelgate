'use client';

/**
 * @tier 3 — skills-scoped. What both usage reports share: the period and its dates, the run search,
 * the pages of the run history, and what shows when the report cannot.
 */

import { Button, Icon, Input, SegmentedControl, Skeleton, Stack, Text } from '@keelgate/hades';
import { fmtNum } from '@keelgate/utils';
import { PERIOD_OPTIONS, type Period } from '../../agents/_lib/spend';
import { LoadErrorAlert } from './load-error-alert';

/** Days and hours are the buckets' own, which are UTC. */
export const bucketDay = (ms: number) =>
  new Date(ms).toLocaleDateString('en-US', { month: 'short', day: 'numeric', timeZone: 'UTC' });

/** The first and last day the figures cover, beside the control that changes them. */
export function UsagePeriod({
  buckets,
  loading,
  period,
  onChange,
}: {
  buckets: { at: number }[] | undefined;
  loading: boolean;
  period: Period;
  onChange: (period: Period) => void;
}) {
  const first = buckets?.length ? bucketDay(buckets[0]!.at) : undefined;
  const last = buckets?.length ? bucketDay(buckets.at(-1)!.at) : undefined;
  return (
    <Stack direction="horizontal" align="center" justify="between" gap="snug" wrap>
      {first !== undefined ? (
        <Text size="supporting" color="muted">
          {first === last ? first : `${first} – ${last}`}
        </Text>
      ) : (
        <Stack style={{ width: 120 }}>{loading && <Skeleton size="xs" />}</Stack>
      )}
      <SegmentedControl
        aria-label="Period"
        value={period}
        options={PERIOD_OPTIONS}
        onChange={(value) => onChange(value as Period)}
      />
    </Stack>
  );
}

export function UsageSearch({
  label,
  value,
  wide,
  onChange,
}: {
  /** What the search finds, which is also its name. */
  label: string;
  value: string;
  /** Beside other controls it keeps a width of its own; on a phone it takes the row. */
  wide: boolean;
  onChange: (value: string) => void;
}) {
  return (
    <Stack style={{ width: wide ? 232 : '100%' }}>
      <Input
        compact
        type="search"
        aria-label={label}
        placeholder={label}
        value={value}
        onChange={(e) => onChange(e.target.value)}
        startAdornment={<Icon name="search" size="2xs" label="" />}
      />
    </Stack>
  );
}

export function UsagePager({
  from,
  to,
  total,
  onPrevious,
  onNext,
}: {
  from: number;
  to: number;
  total: number;
  /** Absent on the first page. */
  onPrevious?: () => void;
  /** Absent on the last page. */
  onNext?: () => void;
}) {
  return (
    <Stack
      direction="horizontal"
      align="center"
      justify="between"
      gap="snug"
      paddingInline="comfortable"
      paddingBlock="cozy"
    >
      <Text size="caption" color="muted" tabular>
        {fmtNum(from)}–{fmtNum(to)} of {fmtNum(total)}
      </Text>
      <Stack direction="horizontal" gap="snug">
        <Button variant="outline" size="sm" disabled={!onPrevious} onClick={onPrevious}>
          Previous
        </Button>
        <Button variant="outline" size="sm" disabled={!onNext} onClick={onNext}>
          Next
        </Button>
      </Stack>
    </Stack>
  );
}

/** The report's figures could not be read. */
export function UsageFailed({ status, retry }: { status: number; retry: () => void }) {
  return (
    <LoadErrorAlert
      title="Usage did not load"
      error={{ status, message: 'The figures could not be read.' }}
      onRetry={retry}
    />
  );
}
