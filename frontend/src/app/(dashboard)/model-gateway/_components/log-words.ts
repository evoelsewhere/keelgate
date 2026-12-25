/** @tier 3 — logs-scoped. What the request log says about a request. */
import { fmtDate, fmtNum } from '@keelgate/utils';
import type { InferenceUsageRecord, InferenceUsageStatus } from '../_types';

const RESULTS: Record<InferenceUsageStatus, string> = {
  success: 'Succeeded',
  provider_error: 'Provider error',
  policy_denied: 'Denied by policy',
  model_not_found: 'Model not found',
  budget_exceeded: 'Limit reached',
  auth_error: 'Not signed in',
  timeout: 'Timed out',
  routing_failed: 'No route',
  canceled: 'Canceled',
};

export const resultWords = (status: InferenceUsageStatus): string => RESULTS[status] ?? status;

export const RESULT_OPTIONS = Object.entries(RESULTS).map(([value, label]) => ({ value, label }));

/** What the gateway's `status` filter calls every result but success. */
export const FAILED = 'failed';
const FAILURES = Object.keys(RESULTS).filter((status) => status !== 'success');

/** The results a `status` filter names, as the gateway and the address write it. Unknown ones are left out. */
export function chosenResults(filter: string): Set<string> {
  const parts = filter.split(',').flatMap((part) => (part === FAILED ? FAILURES : [part]));
  return new Set(parts.filter((part) => Object.hasOwn(RESULTS, part)));
}

/** These results as a `status` filter. Empty for none and for all, which both filter nothing. */
export function resultFilter(chosen: Set<string>): string {
  const failures = FAILURES.filter((status) => chosen.has(status));
  const success = chosen.has('success');
  if (failures.length === FAILURES.length) return success ? '' : FAILED;
  return [...(success ? ['success'] : []), ...failures].join(',');
}

export const durationWords = (ms: number): string =>
  ms < 1000 ? `${ms}ms` : `${(ms / 1000).toFixed(1)}s`;

export const clockTime = (at: string, timeZone: string): string =>
  new Date(at).toLocaleTimeString('en-GB', { hourCycle: 'h23', timeZone });

export const shortDay = (at: string, timeZone: string): string =>
  new Date(at).toLocaleDateString('en-US', { month: 'short', day: 'numeric', timeZone });

/** The day of a request, or null when that is today. It names the year when that is another one. */
export function dayUnlessToday(at: string, now: number, timeZone: string): string | null {
  const day = fmtDate(at, timeZone);
  const today = fmtDate(new Date(now).toISOString(), timeZone);
  if (day === today) return null;
  return day.slice(-4) === today.slice(-4) ? shortDay(at, timeZone) : day;
}

type Tokens = Pick<
  InferenceUsageRecord,
  'prompt_tokens' | 'completion_tokens' | 'cache_read_input_tokens' | 'cache_creation_input_tokens'
>;

export function tokenSplit(r: Tokens): string {
  return [
    `${fmtNum(r.prompt_tokens)} input`,
    `${fmtNum(r.completion_tokens)} output`,
    r.cache_read_input_tokens > 0 ? `${fmtNum(r.cache_read_input_tokens)} cache read` : null,
    r.cache_creation_input_tokens > 0
      ? `${fmtNum(r.cache_creation_input_tokens)} cache write`
      : null,
  ]
    .filter(Boolean)
    .join(', ');
}
