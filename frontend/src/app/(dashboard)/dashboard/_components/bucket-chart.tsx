'use client';

/**
 * @tier 3 · dashboard-scoped. Counts per slice of time as stacked bars, in the style of DESIGN.md:
 * the first series in the accent, the others in greys, a hairline grid. The legend holds each
 * series' total. The chart takes the focus and its arrow keys walk the tooltip; the same figures
 * stand in a table, where a slice that opens a page is a link.
 */

import { useState } from 'react';
import Link from 'next/link';
import { useRouter } from 'next/navigation';
import {
  Bar,
  BarChart,
  CartesianGrid,
  Rectangle,
  Tooltip,
  XAxis,
  YAxis,
  type BarShapeProps,
} from 'recharts';
import {
  Anchor,
  Button,
  ChartContainer,
  ChartTooltipContent,
  Stack,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
  Text,
} from '@keelgate/hades';
import { fmtCompact } from '../../model-gateway/_components/analytics/chart-format';
import { Swatch } from './widget-parts';

export interface BucketSeries<K extends string> {
  key: K;
  label: string;
  /** Where the legend entry leads, for the series' share of the whole period. */
  href?: string;
}

export type BucketRow<K extends string> = Record<K, number> & {
  /** Unique, as two slices may share a label. */
  start: string;
  label: string;
  /** What the slice covers, where the label is short for the axis. */
  title?: string;
  href?: string;
};

const TICK = { fill: 'var(--color-muted)', fontSize: 11 };
const COLORS = ['var(--block-viz-1)', 'var(--block-viz-2)', 'var(--block-viz-3)'] as const;
/** The surface shows between two segments of a bar. */
const GAP = 2;

const count = (n: number) => n.toLocaleString('en-US');

export function BucketChart<K extends string>({
  label,
  rows,
  series,
  height = 180,
}: {
  /** What the chart shows, for who cannot see it. */
  label: string;
  rows: readonly BucketRow<K>[];
  /** At most three, from the bottom of a bar to its top. */
  series: readonly BucketSeries<K>[];
  height?: number;
}) {
  const [table, setTable] = useState(false);
  const router = useRouter();
  const config = Object.fromEntries(
    series.map((s, i) => [s.key, { label: s.label, color: COLORS[i % COLORS.length]! }]),
  );
  const byStart = new Map(rows.map((r) => [r.start, r]));
  const total = (key: K) => rows.reduce((n, r) => n + r[key], 0);
  const links = rows.some((r) => r.href !== undefined);

  /** Rounds the end of the topmost segment and leaves the gap above every other one. */
  const segment = (index: number) =>
    function Segment(props: BarShapeProps) {
      const row = props.payload as BucketRow<K>;
      const top = series.slice(index + 1).every((s) => row[s.key] === 0);
      const { x, y, width, height: tall, fill } = props;
      const gap = top || tall <= GAP ? 0 : GAP;
      return (
        <Rectangle
          x={x}
          y={y + gap}
          width={width}
          height={Math.max(0, tall - gap)}
          radius={top ? [2, 2, 0, 0] : 0}
          {...(fill !== undefined && { fill })}
        />
      );
    };

  return (
    <Stack gap="snug" align="stretch">
      {table ? (
        <Stack
          style={{ height, overflow: 'auto' }}
          tabIndex={0}
          role="region"
          aria-label={`${label}, as a table`}
        >
          <Table>
            <TableHeader>
              <TableRow>
                <Head>Time</Head>
                {series.map((s) => (
                  <Head key={s.key} align="right">
                    {s.label}
                  </Head>
                ))}
              </TableRow>
            </TableHeader>
            <TableBody>
              {rows.map((r) => (
                <TableRow key={r.start}>
                  <TableCell style={CELL}>
                    {r.href === undefined ? (
                      (r.title ?? r.label)
                    ) : (
                      <Anchor asChild size="sm">
                        <Link href={r.href}>{r.title ?? r.label}</Link>
                      </Anchor>
                    )}
                  </TableCell>
                  {series.map((s) => (
                    <TableCell key={s.key} style={NUMBER}>
                      {count(r[s.key])}
                    </TableCell>
                  ))}
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </Stack>
      ) : (
        <ChartContainer
          config={config}
          height={height}
          role="group"
          aria-label={label}
          {...(links && { style: { cursor: 'pointer' } })}
        >
          <BarChart
            data={[...rows]}
            title={label}
            margin={{ top: 4, right: 0, bottom: 0, left: 0 }}
            onClick={({ activeLabel }) => {
              const href = byStart.get(String(activeLabel))?.href;
              if (href !== undefined) router.push(href);
            }}
          >
            <CartesianGrid stroke="var(--color-border-subtle)" vertical={false} />
            <XAxis
              dataKey="start"
              tickFormatter={(start) => byStart.get(String(start))?.label ?? ''}
              tick={TICK}
              tickLine={false}
              axisLine={false}
              minTickGap={16}
              height={20}
            />
            <YAxis
              tick={TICK}
              tickLine={false}
              axisLine={false}
              allowDecimals={false}
              tickCount={height < 150 ? 3 : 5}
              tickFormatter={(n) => fmtCompact(Number(n))}
              width={36}
            />
            <Tooltip
              cursor={{ fill: 'var(--color-border-subtle)' }}
              isAnimationActive={false}
              content={
                <ChartTooltipContent
                  labelFormatter={(start) => {
                    const row = byStart.get(start);
                    return row?.title ?? row?.label ?? '';
                  }}
                />
              }
            />
            {series.map((s, i) => (
              <Bar
                key={s.key}
                dataKey={s.key}
                stackId="all"
                fill={`var(--color-${s.key})`}
                shape={segment(i)}
                maxBarSize={24}
                isAnimationActive={false}
              />
            ))}
          </BarChart>
        </ChartContainer>
      )}
      <Stack direction="horizontal" align="center" justify="between" gap="snug" wrap>
        <Stack direction="horizontal" align="center" gap="cozy" wrap>
          {series.map((s, i) => {
            const words = `${s.label} ${count(total(s.key))}`;
            return (
              <Stack key={s.key} direction="horizontal" align="center" gap="tight">
                <Swatch color={COLORS[i % COLORS.length]!} />
                {s.href !== undefined && total(s.key) > 0 ? (
                  <Anchor asChild size="sm">
                    <Link href={s.href}>{words}</Link>
                  </Anchor>
                ) : (
                  <Text as="span" size="caption" color="muted" tabular>
                    {words}
                  </Text>
                )}
              </Stack>
            );
          })}
        </Stack>
        <Button size="xs" variant="ghost" onClick={() => setTable((t) => !t)}>
          {table ? 'Show chart' : 'Show table'}
        </Button>
      </Stack>
    </Stack>
  );
}

const CELL = { padding: '6px 8px 6px 0', whiteSpace: 'nowrap' } as const;
const NUMBER = {
  padding: '6px 0 6px 8px',
  textAlign: 'right',
  fontVariantNumeric: 'tabular-nums',
} as const;

/** A column's title as the console writes them, in sentence case. */
export function Head({ children, align }: { children: string; align?: 'right' }) {
  return (
    <TableHead
      {...(align && { align })}
      style={{
        height: 28,
        padding: align ? '0 0 0 8px' : '0 8px 0 0',
        textTransform: 'none',
        letterSpacing: 0,
        whiteSpace: 'normal',
        lineHeight: 1.3,
      }}
    >
      {children}
    </TableHead>
  );
}
