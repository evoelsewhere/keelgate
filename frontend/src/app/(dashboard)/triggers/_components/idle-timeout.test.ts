import { describe, expect, it } from 'vitest';
import { idleTimeoutOf, triggerIdleTimeoutError } from './idle-timeout';
import { initialState, toDraft, validateDelivery } from './trigger-wizard/wizard-state';
import { TRIGGER_KINDS } from './trigger-wizard/kinds';
import { toTriggerRow, toTriggerUpdateRequest } from '../_types';

const state = (idleTimeoutSecs: number | null) => ({
  ...initialState(TRIGGER_KINDS.manual, []),
  idleTimeoutSecs,
});

describe('the idle timeout of a trigger', () => {
  it('takes the install default when off or empty', () => {
    for (const secs of [null, Number.NaN]) {
      expect(idleTimeoutOf(secs)).toBeUndefined();
      expect(validateDelivery(state(secs)).valid).toBe(true);
      expect(toDraft(TRIGGER_KINDS.manual, state(secs))).not.toHaveProperty('idleTimeoutSecs');
    }
  });

  it('takes 1 to 86400 seconds and nothing outside', () => {
    for (const secs of [1, 300, 86400]) expect(triggerIdleTimeoutError(secs)).toBeUndefined();
    for (const secs of [0, 86401]) {
      expect(validateDelivery(state(secs))).toEqual({
        valid: false,
        hint: 'Idle timeout must be a whole number from 1 to 86400 seconds.',
      });
    }
  });

  it('reads it from the API and writes 0 to clear it', () => {
    const wire = { id: 't1' } as Parameters<typeof toTriggerRow>[0];
    expect(toTriggerRow({ ...wire, idle_timeout_secs: 600 }).idleTimeoutSecs).toBe(600);
    expect(toTriggerRow(wire)).not.toHaveProperty('idleTimeoutSecs');
    expect(toTriggerUpdateRequest({ idleTimeoutSecs: 0 })).toEqual({ idle_timeout_secs: 0 });
  });
});
