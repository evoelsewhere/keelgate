// The look of each kind of node in a factory's diagram (DESIGN.md, Factory diagrams).

import type { CSSProperties } from 'react';
import type { IconName } from '@keelgate/hades';
import type { EdgeKind } from '../../_lib/flow-layout';
import type { NodeKind } from '../../_lib/flow-model';

export interface KindLook {
  /** What the legend calls it. */
  label: string;
  icon: IconName;
  color: string;
}

export const KIND_LOOK: Record<NodeKind, KindLook> = {
  trigger: { label: 'Trigger', icon: 'zap', color: 'var(--color-flow-start)' },
  work: { label: 'Works', icon: 'bot', color: 'var(--color-flow-work)' },
  check: { label: 'Checks', icon: 'shield-check', color: 'var(--color-flow-check)' },
  decide: { label: 'Decides', icon: 'thumbs-up', color: 'var(--color-flow-decide)' },
  person: { label: 'Person', icon: 'user', color: 'var(--color-flow-decide)' },
  watch: { label: 'Watches', icon: 'clock', color: 'var(--color-flow-watch)' },
};

export const EDGE_COLOR: Record<EdgeKind, string> = {
  start: 'var(--color-flow-start)',
  next: 'var(--color-flow-work)',
  back: 'var(--color-flow-back)',
};

/** One value for the light theme and one for the dark. */
export const byTheme = (light: string, dark: string) => `light-dark(${light}, ${dark})`;

/** The ground of a node. A little of a deep colour on a light ground looks grey, so there it is of a paler step. */
export const fillOf = (color: string) =>
  byTheme(
    tint(`oklch(from ${color} 0.82 c h)`, 26, 'var(--color-surface)'),
    tint(color, 11, 'var(--color-background)'),
  );

/**
 * Moves the one dash of a line with `pathLength` 100 along it, again and again. `from` is where the dash starts: its own
 * length to come in from before the line, 0 on a closed one. Nobody sees it who asks for less motion, since the line is
 * clear unless it moves.
 */
export const runAlong = (from: number, seconds: number): CSSProperties =>
  ({
    '--flow-from': from,
    opacity: 0,
    animation: `flow-run ${seconds}s linear infinite`,
  }) as CSSProperties;

/** A tint of a colour over what is behind it. */
export const tint = (color: string, percent: number, on = 'transparent') =>
  `color-mix(in oklab, ${color} ${percent}%, ${on})`;
