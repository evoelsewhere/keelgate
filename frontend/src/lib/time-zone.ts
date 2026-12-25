/**
 * The reader's time zone, whose calendar days the usage pages count. The browser keeps it in a
 * cookie, so that a page rendered on the server and every read after it are cut the same way.
 */

export const TIME_ZONE_COOKIE = 'keelgate_time_zone';

interface CookieJar {
  get(name: string): { value: string } | undefined;
}

/**
 * The time zone a request came with. Undefined, which the services count in UTC, before the browser
 * has set the cookie and for a value that names no time zone.
 */
export function timeZoneOf(cookies: CookieJar): string | undefined {
  const value = cookies.get(TIME_ZONE_COOKIE)?.value;
  // An offset such as "+07:00" is a zone to a browser, but has no calendar the services know.
  if (!value || !/^[A-Za-z]/.test(value)) return undefined;
  try {
    new Intl.DateTimeFormat('en-US', { timeZone: value });
    return value;
  } catch {
    return undefined;
  }
}

/** "2026-12-23": the calendar day of an instant in a time zone. */
export function dayIn(at: number, timeZone: string): string {
  const parts = new Intl.DateTimeFormat('en-US', {
    timeZone,
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
  }).formatToParts(at);
  const part = (type: string) => parts.find((p) => p.type === type)?.value ?? '';
  return `${part('year')}-${part('month')}-${part('day')}`;
}

/** The calendar day `days` before another one. */
export function daysBefore(day: string, days: number): string {
  const at = new Date(`${day}T00:00:00Z`);
  at.setUTCDate(at.getUTCDate() - days);
  return at.toISOString().slice(0, 10);
}
