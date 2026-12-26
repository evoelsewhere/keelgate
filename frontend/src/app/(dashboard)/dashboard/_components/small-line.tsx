'use client';

/**
 * @tier 3 · dashboard-scoped. One figure over the period as a small line without axes, under the
 * value it leads to. The tooltip follows the pointer and the arrow keys. A slice without a figure is
 * a gap in the line, and never a zero.
 */

import { Dot, Line, LineChart, Tooltip, XAxis, YAxis, type DotItemDotProps } from 'recharts';
import { ChartContainer, ChartTooltipContent } from '@keelgate/hades';

export interface LinePoint {
  start: string;
  label: string;
  value: number | null;
}

export function SmallLine({
  name,
  label,
  points,
  format,
}: {
  /** The figure, as the tooltip names it. */
  name: string;
  /** What the line shows, with its first and last figure, for who cannot see it. */
  label: string;
  points: readonly LinePoint[];
  format: (value: number) => string;
}) {
  const labels = new Map(points.map((p) => [p.start, p.label]));
  const has = (i: number) => (points[i]?.value ?? null) !== null;
  return (
    <ChartContainer
      config={{ value: { label: name, color: 'var(--block-viz-1)' } }}
      height={44}
      role="group"
      aria-label={label}
    >
      <LineChart data={[...points]} title={label} margin={{ top: 4, right: 4, bottom: 4, left: 4 }}>
        <XAxis dataKey="start" hide />
        {/* From zero, so that a small change does not look like a cliff. */}
        <YAxis hide domain={[0, (max: number) => (max > 0 ? max : 1)]} />
        <Tooltip
          cursor={{ stroke: 'var(--color-border)' }}
          isAnimationActive={false}
          allowEscapeViewBox={{ y: true }}
          wrapperStyle={{ zIndex: 10 }}
          content={
            <ChartTooltipContent
              formatter={(v) => format(Number(v))}
              labelFormatter={(start) => labels.get(start) ?? ''}
            />
          }
        />
        <Line
          dataKey="value"
          stroke="var(--color-value)"
          strokeWidth={2}
          strokeLinecap="round"
          strokeLinejoin="round"
          isAnimationActive={false}
          // A figure between two gaps has no line to be seen by.
          dot={(props: DotItemDotProps) => {
            const { index, cx, cy } = props;
            const alone = has(index) && !has(index - 1) && !has(index + 1);
            return (
              <Dot
                key={index}
                {...(typeof cx === 'number' && { cx })}
                {...(typeof cy === 'number' && { cy })}
                r={alone ? 2.5 : 0}
                fill="var(--color-value)"
              />
            );
          }}
          activeDot={{ r: 4, strokeWidth: 2, stroke: 'var(--color-surface)' }}
        />
      </LineChart>
    </ChartContainer>
  );
}
