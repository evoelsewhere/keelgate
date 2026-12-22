'use client';

/**
 * @tier 3 — model-gateway-scoped. Promote to src/components/ if a second feature needs this.
 *
 * Requests and errors per day, on two axes because errors are a few per thousand requests. Requests
 * are the first series, in the accent; errors are a dashed grey line. No fill, gradient or box.
 */
import { CartesianGrid, Legend, Line, LineChart, Tooltip, XAxis, YAxis } from 'recharts';
import {
  Card,
  CardContent,
  CardHeader,
  CardTitle,
  ChartContainer,
  ChartLegendContent,
  ChartTooltipContent,
  EmptyState,
} from '@keelgate/hades';
import type { ChartConfig } from '@keelgate/hades';
import { fmtDateAxis, fmtNumCompact } from '@keelgate/utils';
import type { AnalyticsBucket } from '../_types';

const CONFIG: ChartConfig = {
  requests: { label: 'Requests', color: 'var(--block-viz-1, var(--color-accent))' },
  errors: { label: 'Errors', color: 'var(--block-viz-2, var(--color-muted))' },
};

const TICK = { fill: 'var(--color-subtle)', fontSize: 11 };

export function OverviewTrafficChart({ buckets }: { buckets: AnalyticsBucket[] }) {
  const data = buckets.map((b) => ({
    date: b.date,
    requests: b.requests,
    errors: b.failed_requests,
  }));
  const total = data.reduce((sum, d) => sum + d.requests, 0);

  return (
    <Card column>
      <CardHeader compact>
        <CardTitle>Requests and errors, last 14 days</CardTitle>
      </CardHeader>
      <CardContent>
        {total === 0 ? (
          <EmptyState
            icon="activity"
            title="No traffic yet"
            description="Requests appear here once an agent calls the gateway."
          />
        ) : (
          <ChartContainer
            config={CONFIG}
            height={240}
            role="img"
            aria-label={`Requests and errors per day: ${fmtNumCompact(total)} requests over ${data.length} days`}
          >
            <LineChart data={data} margin={{ top: 4, right: 0, bottom: 0, left: 0 }}>
              <CartesianGrid stroke="var(--color-border-subtle)" vertical={false} />
              <XAxis
                dataKey="date"
                tick={TICK}
                tickLine={false}
                axisLine={false}
                tickFormatter={fmtDateAxis}
                minTickGap={32}
              />
              <YAxis
                yAxisId="left"
                tick={TICK}
                tickLine={false}
                axisLine={false}
                tickFormatter={fmtNumCompact}
                width={40}
              />
              <YAxis
                yAxisId="right"
                orientation="right"
                tick={TICK}
                tickLine={false}
                axisLine={false}
                tickFormatter={fmtNumCompact}
                width={32}
              />
              <Tooltip
                cursor={{ stroke: 'var(--color-border-subtle)', strokeWidth: 1 }}
                content={<ChartTooltipContent labelFormatter={fmtDateAxis} />}
              />
              <Legend content={<ChartLegendContent />} verticalAlign="bottom" />
              <Line
                yAxisId="left"
                type="monotone"
                dataKey="requests"
                stroke="var(--color-requests)"
                strokeWidth={2}
                dot={false}
                isAnimationActive={false}
              />
              <Line
                yAxisId="right"
                type="monotone"
                dataKey="errors"
                stroke="var(--color-errors)"
                strokeWidth={2}
                strokeDasharray="4 3"
                dot={false}
                isAnimationActive={false}
              />
            </LineChart>
          </ChartContainer>
        )}
      </CardContent>
    </Card>
  );
}
