/**
 * @tier 3 — model-gateway-scoped. The legend under a multi-series chart: one swatch per series
 * that draws the series' own line dash and point marker, so the legend reads in greyscale too.
 * Wraps onto further rows on narrow screens; long labels truncate with the full name as a tooltip.
 */
import { Stack, Text } from '@keelgate/hades';
import { ChartMarkerShape } from './chart-marker';
import type { ChartSeriesStyle } from './chart-series';

export interface SeriesLegendItem {
  key: string;
  label: string;
  style: ChartSeriesStyle;
}

const SWATCH_WIDTH = 24;
const SWATCH_HEIGHT = 10;

function Swatch({ style }: { style: ChartSeriesStyle }) {
  return (
    <svg
      width={SWATCH_WIDTH}
      height={SWATCH_HEIGHT}
      viewBox={`0 0 ${SWATCH_WIDTH} ${SWATCH_HEIGHT}`}
      aria-hidden
      focusable="false"
    >
      <line
        x1={0}
        x2={SWATCH_WIDTH}
        y1={SWATCH_HEIGHT / 2}
        y2={SWATCH_HEIGHT / 2}
        stroke={style.color}
        strokeWidth={style.strokeWidth}
        strokeDasharray={style.dash}
      />
      <ChartMarkerShape
        marker={style.marker}
        cx={SWATCH_WIDTH / 2}
        cy={SWATCH_HEIGHT / 2}
        r={3}
        color={style.color}
      />
    </svg>
  );
}

export function SeriesLegend({ items }: { items: SeriesLegendItem[] }) {
  return (
    <Stack direction="horizontal" wrap align="center" gap="comfortable" data-slot="series-legend">
      {items.map((item) => (
        <Stack key={item.key} direction="horizontal" align="center" gap="snug" minWidth="none">
          <Swatch style={item.style} />
          <Text as="span" size="caption" color="muted" truncate title={item.label}>
            {item.label}
          </Text>
        </Stack>
      ))}
    </Stack>
  );
}
