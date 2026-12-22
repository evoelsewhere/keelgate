import { describe, expect, it } from 'vitest';

import { makeTrigger } from './fixtures';
import { triggerState } from './trigger-state';

const fired = { ...makeTrigger().stats, lastFiredAt: '2026-07-28T00:00:00Z' };
const trigger = (overrides: Parameters<typeof makeTrigger>[0] = {}) =>
  makeTrigger({ stats: fired, ...overrides });

describe('triggerState', () => {
  it('reads one state per trigger, in words', () => {
    expect(triggerState(trigger()).label).toBe('Working');
    expect(triggerState(trigger({ enabled: false })).label).toBe('Off');
    expect(triggerState(makeTrigger()).label).toBe('Never fired');
    expect(triggerState(trigger({ consecutiveFailures: 2 })).label).toBe('Failing');
  });

  it('takes the most urgent one when several apply', () => {
    const paused = {
      autoPausedAt: '2026-07-28T00:00:00Z',
      enabled: false,
      consecutiveFailures: 10,
    };
    expect(triggerState(trigger(paused)).label).toBe('Paused after failures');
    expect(triggerState(trigger({ ...paused, sourceMissing: true })).label).toBe('Source deleted');
  });

  it('does not call a turned-off trigger failing', () => {
    expect(triggerState(trigger({ enabled: false, consecutiveFailures: 2 })).label).toBe('Off');
  });

  it('says how many failures in a row, for the failing state only', () => {
    expect(triggerState(trigger({ consecutiveFailures: 1 })).detail).toBe('1 failure in a row');
    expect(triggerState(trigger({ consecutiveFailures: 3 })).detail).toBe('3 failures in a row');
    expect(triggerState(trigger()).detail).toBeUndefined();
  });
});
