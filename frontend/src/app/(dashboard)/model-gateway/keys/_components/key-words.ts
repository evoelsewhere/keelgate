/** @tier 3 — keys-scoped. What the API key list says about a key. */
import { fmtDate } from '@keelgate/utils';
import type { PAT } from '@keelgate/shared/api';

export type KeyState = 'active' | 'expiring' | 'expired' | 'revoked';

export interface KeyStatus {
  state: KeyState;
  label: string;
  /** The colour of the dot beside the word. */
  dot: 'healthy' | 'degraded' | 'error' | 'muted';
}

const DAY_MS = 86_400_000;

/** From this many days before its end, a key says how many are left. */
const EXPIRING_DAYS = 14;

export function keyStatus(
  { expires_at, revoked_at }: Pick<PAT, 'expires_at' | 'revoked_at'>,
  now: number,
): KeyStatus {
  if (revoked_at) return { state: 'revoked', label: 'Revoked', dot: 'muted' };
  const left = Date.parse(expires_at) - now;
  if (left <= 0) return { state: 'expired', label: 'Expired', dot: 'error' };
  if (left > EXPIRING_DAYS * DAY_MS) return { state: 'active', label: 'Active', dot: 'healthy' };
  const days = Math.ceil(left / DAY_MS);
  return {
    state: 'expiring',
    label: `Expires in ${days} ${days === 1 ? 'day' : 'days'}`,
    dot: 'degraded',
  };
}

/** "inference:chat" reads "chat": the first part names the service, "use" says nothing. */
export function shortScope(scope: string): string {
  const parts = scope.split(':');
  if (parts.length > 1 && parts[parts.length - 1] === 'use') parts.pop();
  if (parts.length > 1) parts.shift();
  return parts.join(' ');
}

/** How many permissions a row names before it counts the rest. */
const NAMED = 2;

export function permissionWords(scopes: string[]): string {
  if (scopes.length === 0) return 'None';
  const more = scopes.length - NAMED;
  return `${scopes.slice(0, NAMED).map(shortScope).join(', ')}${more > 0 ? ` +${more}` : ''}`;
}

export function lastUsedWords(at: string | undefined, now: number, timeZone: string): string {
  if (at === undefined) return 'Never';
  const day = fmtDate(at, timeZone);
  if (day === fmtDate(new Date(now).toISOString(), timeZone)) return 'Today';
  if (day === fmtDate(new Date(now - DAY_MS).toISOString(), timeZone)) return 'Yesterday';
  return day;
}
