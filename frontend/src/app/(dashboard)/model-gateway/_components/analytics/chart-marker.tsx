/**
 * @tier 3 — model-gateway-scoped. The point marker of a chart series, as SVG, shared by the
 * chart's data points and its legend swatch so the two always match.
 */
import type { ChartMarker } from './chart-series';

export interface ChartMarkerShapeProps {
  marker: ChartMarker;
  cx: number;
  cy: number;
  /** Half the marker's width in px. */
  r: number;
  color: string;
}

export function ChartMarkerShape({ marker, cx, cy, r, color }: ChartMarkerShapeProps) {
  switch (marker) {
    case 'square':
      return <rect x={cx - r} y={cy - r} width={r * 2} height={r * 2} fill={color} />;
    case 'diamond':
      return (
        <polygon
          points={`${cx},${cy - r - 1} ${cx + r + 1},${cy} ${cx},${cy + r + 1} ${cx - r - 1},${cy}`}
          fill={color}
        />
      );
    case 'triangle':
      return (
        <polygon
          points={`${cx},${cy - r - 1} ${cx + r + 1},${cy + r} ${cx - r - 1},${cy + r}`}
          fill={color}
        />
      );
    default:
      return <circle cx={cx} cy={cy} r={r} fill={color} />;
  }
}
