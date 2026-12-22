'use client';

/** @tier 3 · agents/[slug]-scoped. Run counts by duration, with an overflow bar and a p95 marker when capped. */

import { Bar, BarChart, Cell, ReferenceLine, XAxis, YAxis } from 'recharts';
import { ChartContainer, Stack, Text, donutSegmentColor } from '@keelgate/hades';
import { formatDuration } from '../../_types';
import type { AgentRunStats } from '@keelgate/shared/api';

/** Sized so the tile, with its single axis line, is as tall as the tiles beside it. */
const CHART_HEIGHT = 62;

/** The histogram has this many bars; a bar after them holds the overflow. */
const BUCKETS = 10;
const OVERFLOW_BAR = BUCKETS;
/** Headroom above the tallest bar, as a multiple of it, so the p95 line clears the bars. */
const HEADROOM = 1.2;

const CHART_CONFIG = { runs: { label: 'Runs', color: 'var(--color-accent)' } };

/** Axis labels drop empty trailing units: 29m, not 29m 0s. */
const compact = (ms: number) => formatDuration(ms).replace(/ 0[ms]$/, '');

/** Rounds the approximate cap label to whole minutes. */
const capLabel = (ms: number) => (ms >= 60_000 ? `${Math.round(ms / 60_000)}m` : compact(ms));

function Figure({ label, value }: { label: string; value: string }) {
  return (
    <Stack direction="horizontal" align="baseline" justify="between" gap="snug">
      <Text size="caption" color="muted">
        {label}
      </Text>
      <Text mono tabular size="caption" style={{ whiteSpace: 'nowrap' }}>
        {value}
      </Text>
    </Stack>
  );
}

export function DurationHistogram({
  durations,
  finished,
}: {
  durations: AgentRunStats['durations'];
  finished: number;
}) {
  const {
    median_ms: medianMs,
    p95_ms: p95Ms,
    p99_ms: p99Ms,
    longest_ms: longestMs,
    capped,
    buckets,
    overflow,
  } = durations;
  // The bars span 0 to p99, or to the longest run when there are too few runs for p99 to mean anything.
  const range = capped ? p99Ms : longestMs;
  const bucketOf = (ms: number) =>
    range > 0 ? Math.min(BUCKETS - 1, Math.floor((ms / range) * BUCKETS)) : -1;
  const medianBucket = bucketOf(medianMs);
  const p95Bucket = bucketOf(p95Ms);
  const data = [...buckets, ...(overflow > 0 ? [overflow] : [])].map((count, i) => ({
    bucket: String(i),
    count,
  }));
  return (
    <Stack
      gap="tight"
      role="img"
      aria-label={
        finished > 0
          ? `Run durations, ${finished} finished runs. Median ${formatDuration(medianMs)}${capped ? `, p95 ${formatDuration(p95Ms)}` : ''}, longest ${formatDuration(longestMs)}.`
          : 'Run durations, no finished runs.'
      }
    >
      <ChartContainer config={CHART_CONFIG} height={CHART_HEIGHT}>
        <BarChart data={data} margin={{ top: 0, right: 0, bottom: 0, left: 0 }} barCategoryGap={2}>
          <XAxis dataKey="bucket" hide />
          <YAxis hide domain={[0, (max: number) => Math.max(1, max * HEADROOM)]} />
          <ReferenceLine y={0} stroke="var(--color-border)" />
          <Bar
            dataKey="count"
            radius={[2, 2, 0, 0]}
            isAnimationActive={false}
            minPointSize={(value: number | null | undefined) => (value && value > 0 ? 2 : 0)}
          >
            {data.map((d, i) => (
              <Cell
                key={d.bucket}
                fill={
                  i === OVERFLOW_BAR
                    ? 'var(--color-subtle)'
                    : donutSegmentColor(i === medianBucket ? 0 : 2)
                }
              />
            ))}
          </Bar>
          {capped && (
            <ReferenceLine
              x={String(p95Bucket)}
              stroke="var(--color-muted)"
              strokeDasharray="3 2"
            />
          )}
        </BarChart>
      </ChartContainer>
      <Stack direction="horizontal" align="center" justify="between">
        <Text size="caption" color="subtle">
          0s
        </Text>
        {overflow > 0 && (
          <Text size="caption" color="subtle">
            {`>${capLabel(p99Ms)}`}
          </Text>
        )}
      </Stack>
      {/* The figures sit under the chart: a tile is 140 to 190px wide, where labels inside it met. */}
      {capped && <Figure label="p95" value={compact(p95Ms)} />}
      <Figure label="Longest" value={finished > 0 ? compact(longestMs) : '–'} />
    </Stack>
  );
}
