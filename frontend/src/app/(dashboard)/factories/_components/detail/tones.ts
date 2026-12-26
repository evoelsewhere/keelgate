// The look of each kind of node in a factory's diagram (DESIGN.md, Factory diagrams).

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
  trigger: { label: 'Trigger', icon: 'zap', color: 'var(--color-status-degraded)' },
  work: { label: 'Works', icon: 'bot', color: 'var(--color-flow-work)' },
  check: { label: 'Checks', icon: 'shield-check', color: 'var(--color-flow-check)' },
  decide: { label: 'Decides', icon: 'thumbs-up', color: 'var(--color-flow-decide)' },
  person: { label: 'Person', icon: 'user', color: 'var(--color-flow-decide)' },
  watch: { label: 'Watches', icon: 'clock', color: 'var(--color-muted)' },
};

export const EDGE_COLOR: Record<EdgeKind, string> = {
  start: 'var(--color-status-degraded)',
  next: 'var(--color-flow-work)',
  back: 'var(--color-status-error)',
};

/** A tint of a colour over what is behind it. */
export const tint = (color: string, percent: number, on = 'transparent') =>
  `color-mix(in oklab, ${color} ${percent}%, ${on})`;
