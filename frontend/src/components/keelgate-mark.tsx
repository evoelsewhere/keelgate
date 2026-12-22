/**
 * @tier 2 — keelgate-domain-aware: the product mark. Used by: the brand story.
 * Two nested arches: the outer one is the gate, the inner one the keel, which runs on below it.
 * The geometry is the one in `src/app/icon.svg`, without its tile, so the mark sits inline with text.
 */

/** The mark's bounds in the units of `src/app/icon.svg`, strokes included. */
const WIDTH = 488;
const HEIGHT = 546;
const VIEW_BOX = `-244 -274 ${WIDTH} ${HEIGHT}`;

/** The mark's width at a height, for a box that must be sized before the mark is drawn. */
export function keelgateMarkWidth(height: number): number {
  return (height * WIDTH) / HEIGHT;
}

export interface KeelgateMarkProps {
  /** Height in pixels. The width follows. */
  size: number;
  /** `brand` draws the keel in the accent. `mono` draws both arches in the text colour. */
  tone?: 'brand' | 'mono';
  /** Draws one arch alone, in its place, so two layers can move apart. Both by default. */
  part?: 'gate' | 'keel';
}

/** The product mark as inline SVG. Decorative: the text beside it carries the name. */
export function KeelgateMark({ size, tone = 'brand', part }: KeelgateMarkProps) {
  return (
    <svg
      width={keelgateMarkWidth(size)}
      height={size}
      viewBox={VIEW_BOX}
      fill="none"
      strokeLinecap="round"
      strokeLinejoin="round"
      style={{ display: 'block', flex: 'none' }}
      aria-hidden
    >
      {part !== 'keel' && (
        <path
          d="M-200 195V-30A200 200 0 0 1 200 -30V195"
          stroke="var(--color-foreground)"
          strokeWidth={88}
        />
      )}
      {part !== 'gate' && (
        <path
          d="M-64 240V-10A64 64 0 0 1 64 -10V240"
          stroke={tone === 'mono' ? 'var(--color-foreground)' : 'var(--color-border-accent)'}
          strokeWidth={64}
        />
      )}
    </svg>
  );
}
