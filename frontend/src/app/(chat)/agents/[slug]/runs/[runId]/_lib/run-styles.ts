/** Styles the run page's panes share, where no Hades prop covers them. */
import type { CSSProperties } from 'react';

const HAIRLINE = 'var(--color-border-subtle)';
/**
 * A pane divider, drawn as a one-pixel inset shadow on one edge rather than a CSS border (DESIGN.md
 * §6: shadows replace borders), so a pane's size never shifts by the line.
 */
export const EDGE = {
  top: `inset 0 1px 0 ${HAIRLINE}`,
  bottom: `inset 0 -1px 0 ${HAIRLINE}`,
  left: `inset 1px 0 0 ${HAIRLINE}`,
  right: `inset -1px 0 0 ${HAIRLINE}`,
} as const;
/** A box's outline, as a zero-blur, one-pixel shadow ring. */
export const RING = `0 0 0 1px ${HAIRLINE}`;
/** A hairline inside a tool block, fainter than the pane dividers. */
export const HAIR = '1px solid color-mix(in oklch, var(--color-foreground) 6%, transparent)';
/** An icon button on a phone: 40px square, the smallest touch target the portal allows. */
export const TOUCH: CSSProperties = { width: 40, height: 40 };
/** A short label that keeps to one line beside text that truncates. */
export const NOWRAP: CSSProperties = { whiteSpace: 'nowrap', flexShrink: 0 };
/** The column of text to read. */
export const READING_WIDTH = 760;
/** The page's one column: its header, tabs, lines and composer share both edges, whatever the screen. */
export const COLUMN_WIDTH = 960;
/** The column in the middle of its pane. `side` is the room beside it that is part of the box. */
export const columnStyle = (side = 0): CSSProperties => ({
  width: '100%',
  maxWidth: COLUMN_WIDTH + 2 * side,
  marginInline: 'auto',
});
/** Milliseconds a composer handed over from the chat page takes to move into place. */
export const COMPOSER_MOVE_MS = 280;

/** A branch source's name without the "branch " its label leads with. */
export const branchName = (label: string) => label.replace(/^branch /, '');
