/** @tier 3 — triggers-scoped. The rules of a trigger's idle timeout. No React. */
import { LIMITS } from '../_types';

/** Where the idle timeout starts when it is switched on: the install's own default for a trigger. */
export const DEFAULT_TRIGGER_IDLE_TIMEOUT_SECS = 300;

/** The idle timeout the trigger sets, or nothing when it takes the install default. */
export function idleTimeoutOf(secs: number | null): number | undefined {
  return secs === null || Number.isNaN(secs) ? undefined : secs;
}

/** Why the API would refuse this idle timeout, in the words the agent's field uses. */
export function triggerIdleTimeoutError(secs: number | null): string | undefined {
  const value = idleTimeoutOf(secs);
  const { min, max } = LIMITS.idleTimeout;
  return value === undefined || (value >= min && value <= max)
    ? undefined
    : `Idle timeout must be a whole number from ${min} to ${max} seconds.`;
}
