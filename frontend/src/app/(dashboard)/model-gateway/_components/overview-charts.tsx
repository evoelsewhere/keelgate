'use client';

/**
 * @tier 3 — model-gateway-scoped. Requests and errors per day, one chart and one axis each. They
 * share the days and the height, so a dip in one lines up with the other.
 */
import { Bar, BarChart, CartesianGrid, Tooltip, XAxis, YAxis } from 'recharts';
import {
  Card,
  CardContent,
  CardHeader,
  CardTitle,
  ChartContainer,
  ChartTooltipContent,
  Stack,
} from '@keelgate/hades';
import type { FilledBucket } from '../_utils/fill-days';
import { AnalyticsLineChart } from './analytics/analytics-line-chart';
import { fmtCompact, fmtPeriodTick } from './analytics/chart-format';
import { seriesStyle } from './analytics/chart-series';

const HEIGHT = 200;
const AXIS_WIDTH = 44;
const TICK = { fill: 'var(--color-muted)', fontSize: 11 };

/** Errors are columns in a light neutral: a count beside the traffic, not an alarm. */
const ERRORS = { value: { label: 'Errors', color: 'var(--block-viz-3, var(--color-subtle))' } };

/** Side by side at 3 to 2 where both have room, else one over the other. */
const WIDE = { flex: '3 1 27rem', minWidth: 0 } as const;
const NARROW = { flex: '2 1 17rem', minWidth: 0 } as const;

function ErrorsChart({ buckets, days }: { buckets: FilledBucket[]; days: number }) {
  const data = buckets.map((b) => ({ period: b.date, value: b.failed_requests }));
  const title = `Errors per day, last ${days} days`;
  return (
    <Card column>
      <CardHeader compact>
        <CardTitle>{title}</CardTitle>
      </CardHeader>
      <CardContent>
        <ChartContainer config={ERRORS} height={HEIGHT} role="img" aria-label={title}>
          <BarChart data={data} margin={{ top: 4, right: 20, bottom: 0, left: 0 }}>
            <CartesianGrid stroke="var(--color-border-subtle)" vertical={false} />
            <XAxis
              dataKey="period"
              tick={TICK}
              tickLine={false}
              axisLine={false}
              tickFormatter={fmtPeriodTick}
              minTickGap={24}
            />
            <YAxis
              tick={TICK}
              tickLine={false}
              axisLine={false}
              tickFormatter={(n) => fmtCompact(Number(n))}
              width={AXIS_WIDTH}
              allowDecimals={false}
            />
            <Tooltip
              cursor={{ fill: 'var(--color-border-subtle)' }}
              content={<ChartTooltipContent formatter={(v) => fmtCompact(Number(v))} />}
            />
            <Bar dataKey="value" fill="var(--color-value)" isAnimationActive={false} />
          </BarChart>
        </ChartContainer>
      </CardContent>
    </Card>
  );
}

export function OverviewCharts({ buckets, days }: { buckets: FilledBucket[]; days: number }) {
  return (
    <Stack direction="horizontal" wrap align="stretch" gap="comfortable">
      <Stack style={WIDE}>
        <AnalyticsLineChart
          title={`Requests per day, last ${days} days`}
          data={buckets.map((b) => ({ period: b.date, value: b.requests }))}
          series={[{ key: 'value', label: 'Requests', style: seriesStyle(0) }]}
          formatValue={fmtCompact}
          allowDecimals={false}
          axisWidth={AXIS_WIDTH}
          height={HEIGHT}
        />
      </Stack>
      <Stack style={NARROW}>
        <ErrorsChart buckets={buckets} days={days} />
      </Stack>
    </Stack>
  );
}
