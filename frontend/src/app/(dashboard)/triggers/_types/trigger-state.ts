// The one word a trigger is in. Derived from the row alone, so the list and the
// trigger dialog cannot disagree.

import type { TriggerRow } from './index';

export interface TriggerState {
  label: string;
  /** The status dot's tone. */
  tone: 'healthy' | 'degraded' | 'error' | 'idle';
  /** What the word leaves out, for a tooltip. */
  detail?: string;
}

type StateInput = Pick<
  TriggerRow,
  'sourceMissing' | 'autoPausedAt' | 'enabled' | 'consecutiveFailures' | 'stats'
>;

/** One state per trigger, the most urgent first. */
export function triggerState(t: StateInput): TriggerState {
  if (t.sourceMissing) return { label: 'Source deleted', tone: 'error' };
  if (t.autoPausedAt !== null) return { label: 'Paused after failures', tone: 'degraded' };
  if (!t.enabled) return { label: 'Off', tone: 'idle' };
  if (t.consecutiveFailures > 0) {
    const n = t.consecutiveFailures;
    return {
      label: 'Failing',
      tone: 'error',
      detail: `${n} failure${n === 1 ? '' : 's'} in a row`,
    };
  }
  if (t.stats.lastFiredAt === null) return { label: 'Never fired', tone: 'idle' };
  return { label: 'Working', tone: 'healthy' };
}
