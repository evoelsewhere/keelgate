/**
 * @tier 3 — model-gateway-scoped. How a chart series looks, by its position.
 *
 * DESIGN.md "Data Visualisation": the first series is the accent (`--block-viz-1`), series 2-4 are
 * greys of clearly different lightness (`--block-viz-2` to `--block-viz-4`) that are also told
 * apart by line dash and point marker, so a chart reads in greyscale. Series past the fourth share
 * `--block-viz-rest` and must be named in the legend.
 *
 * The `--block-viz-*` tokens are read first; the fallbacks are Hades semantic tokens (the accent
 * and tints of the foreground, which flip with the theme) so a chart renders correctly in light and
 * dark until the tokens exist in Hades.
 * @promote-to-tier-2 if: a second feature area draws multi-series charts.
 */

export type ChartMarker = 'circle' | 'square' | 'diamond' | 'triangle';

export interface ChartSeriesStyle {
  color: string;
  /** SVG `stroke-dasharray`; undefined is a solid line. */
  dash: string | undefined;
  marker: ChartMarker;
  strokeWidth: number;
}

/** The most series a chart names individually; the rest roll into one "Other" series. */
export const MAX_NAMED_SERIES = 4;

const STYLES: readonly ChartSeriesStyle[] = [
  {
    color: 'var(--block-viz-1, var(--color-accent))',
    dash: undefined,
    marker: 'circle',
    strokeWidth: 2,
  },
  {
    color: 'var(--block-viz-2, color-mix(in oklch, var(--color-foreground) 72%, transparent))',
    dash: '6 3',
    marker: 'square',
    strokeWidth: 1.5,
  },
  {
    color: 'var(--block-viz-3, color-mix(in oklch, var(--color-foreground) 48%, transparent))',
    dash: '2 3',
    marker: 'diamond',
    strokeWidth: 1.5,
  },
  {
    color: 'var(--block-viz-4, color-mix(in oklch, var(--color-foreground) 30%, transparent))',
    dash: '8 3 2 3',
    marker: 'triangle',
    strokeWidth: 1.5,
  },
];

const REST: ChartSeriesStyle = {
  color: 'var(--block-viz-rest, color-mix(in oklch, var(--color-foreground) 24%, transparent))',
  dash: '1 3',
  marker: 'circle',
  strokeWidth: 1.5,
};

/** The style of the series at `index` (0 is the first). Past the fourth it is the shared rest style. */
export function seriesStyle(index: number): ChartSeriesStyle {
  return STYLES[index] ?? REST;
}

/** The accent, for a chart or bar list with a single series. */
export const ACCENT_SERIES = STYLES[0] as ChartSeriesStyle;
