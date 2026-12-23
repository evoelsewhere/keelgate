'use client';

/**
 * @tier 3 — model-gateway-scoped. A titled card holding a multi-series line chart over time, in the
 * DESIGN.md chart style: hairline gridlines, 11px muted axis labels, the first series in the accent,
 * the next three in greys told apart by dash and marker, and a legend that draws each series' own
 * swatch. The caller chooses the series and the number formats.
 * @promote-to-tier-2 if: a second feature area draws line charts over time.
 */
import { useMemo } from 'react';
import { CartesianGrid, Line, LineChart, Tooltip, XAxis, YAxis } from 'recharts';
import {
  Card,
  CardContent,
  CardHeader,
  CardTitle,
  ChartContainer,
  ChartTooltipContent,
  Stack,
  type ChartConfig,
} from '@keelgate/hades';
import { useIsDesktop } from '@keelgate/components';
import { ChartMarkerShape } from './chart-marker';
import { fmtPeriodTick } from './chart-format';
import type { ChartSeriesStyle } from './chart-series';
import { SeriesLegend } from './series-legend';

export interface LineChartSeries {
  /** The key of the value in each data row. */
  key: string;
  label: string;
  style: ChartSeriesStyle;
}

/** A null value leaves a gap in its line. */
export type LineChartRow = { period: string } & Record<string, string | number | null>;

export interface AnalyticsLineChartProps {
  /** The question the chart answers, in plain words. */
  title: string;
  data: ReadonlyArray<{ period: string }>;
  series: LineChartSeries[];
  /** A value in the tooltip. */
  formatValue: (value: number) => string;
  /** A tick on the value axis; defaults to `formatValue`. */
  formatAxis?: (value: number) => string;
  /** Width reserved for the value axis labels, in px. */
  axisWidth?: number;
  /** Figures that explain the chart, beside it from a wide screen on and under it before. */
  aside?: React.ReactNode;
  /** The plot's height in px, where the chart stands beside another of the same height. */
  height?: number;
  /** Turn off for a count, which has no half ticks: they would round to the same label. */
  allowDecimals?: boolean;
}

/** Below this many points a marker on each point reads cleanly; above it the line alone does. */
const MARKER_MAX_POINTS = 14;

const DESKTOP_HEIGHT = 240;
const NARROW_HEIGHT = 200;

export function AnalyticsLineChart({
  title,
  data,
  series,
  formatValue,
  formatAxis = formatValue,
  axisWidth = 48,
  aside,
  height,
  allowDecimals = true,
}: AnalyticsLineChartProps) {
  const isDesktop = useIsDesktop();
  const showMarkers = data.length <= MARKER_MAX_POINTS;

  const config = useMemo<ChartConfig>(
    () => Object.fromEntries(series.map((s) => [s.key, { label: s.label, color: s.style.color }])),
    [series],
  );
  const legend = useMemo(
    () => series.map((s) => ({ key: s.key, label: s.label, style: s.style })),
    [series],
  );

  return (
    <Card column>
      <CardHeader compact>
        <CardTitle>{title}</CardTitle>
      </CardHeader>
      <CardContent>
        <Stack direction={{ base: 'vertical', lg: 'horizontal' }} gap="relaxed" minWidth="none">
          <Stack gap="cozy" minWidth="none" grow>
            <ChartContainer
              config={config}
              height={height ?? (isDesktop ? DESKTOP_HEIGHT : NARROW_HEIGHT)}
              role="img"
              aria-label={`${title}: ${series.map((s) => s.label).join(', ')}`}
            >
              <LineChart data={data} margin={{ top: 4, right: 20, bottom: 0, left: 0 }}>
                <CartesianGrid stroke="var(--color-border-subtle)" vertical={false} />
                <XAxis
                  dataKey="period"
                  tick={{ fill: 'var(--color-muted)', fontSize: 11 }}
                  tickLine={false}
                  axisLine={false}
                  tickFormatter={fmtPeriodTick}
                  minTickGap={isDesktop ? 32 : 24}
                />
                <YAxis
                  tick={{ fill: 'var(--color-muted)', fontSize: 11 }}
                  tickLine={false}
                  axisLine={false}
                  tickFormatter={(n) => formatAxis(Number(n))}
                  width={axisWidth}
                  allowDecimals={allowDecimals}
                />
                <Tooltip
                  cursor={{ stroke: 'var(--color-border)', strokeWidth: 1 }}
                  content={<ChartTooltipContent formatter={(v) => formatValue(Number(v))} />}
                />
                {series.map((s) => (
                  <Line
                    key={s.key}
                    // Straight between points: a curve would draw a dip the data does not have.
                    type="linear"
                    dataKey={s.key}
                    stroke={s.style.color}
                    strokeWidth={s.style.strokeWidth}
                    strokeDasharray={s.style.dash}
                    dot={
                      showMarkers
                        ? (p: { cx?: number; cy?: number | null; index?: number }) =>
                            // An empty point has no place on the axis, so it gets no marker.
                            p.cy === null || p.cy === undefined ? (
                              <g key={`${s.key}-${p.index ?? 0}`} />
                            ) : (
                              <ChartMarkerShape
                                key={`${s.key}-${p.index ?? 0}`}
                                marker={s.style.marker}
                                cx={p.cx ?? 0}
                                cy={p.cy}
                                r={3}
                                color={s.style.color}
                              />
                            )
                        : false
                    }
                    activeDot={{ r: 4, fill: s.style.color, stroke: 'var(--color-surface)' }}
                    isAnimationActive={false}
                  />
                ))}
              </LineChart>
            </ChartContainer>
            {series.length > 1 && <SeriesLegend items={legend} />}
          </Stack>
          {aside !== undefined && <Stack minWidth="form-field-sm">{aside}</Stack>}
        </Stack>
      </CardContent>
    </Card>
  );
}
