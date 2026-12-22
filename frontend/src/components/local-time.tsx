'use client';

/**
 * @tier 2 — App-level shared (no keelgate domain knowledge). Used by: every page that shows a date
 * or how long ago something was.
 *
 * The server knows neither the reader's time zone nor their clock, so a date that it writes can
 * differ from the one the browser writes, and React reports the difference as a hydration error.
 * Both render the first pass in UTC and at the time the server rendered the page; the reader's own
 * zone and clock follow at once.
 */
import { createContext, use, useSyncExternalStore, type ReactNode } from 'react';
import { relativeTime } from '@keelgate/lib/relative-time';
import { fmtDate, localTimeZone } from '@keelgate/utils';

const RenderedAt = createContext<number | undefined>(undefined);

/** Carries the time at which the server rendered the page. The root layout sets it. */
export function RenderedAtProvider({ value, children }: { value: number; children: ReactNode }) {
  return <RenderedAt value={value}>{children}</RenderedAt>;
}

const never = () => () => {};

/** False on the server and in the first pass that takes over its HTML, true from then on. */
function useHydrated(): boolean {
  return useSyncExternalStore(
    never,
    () => true,
    () => false,
  );
}

/** The time zone to format a date in: UTC on the server, then the reader's own. */
export function useTimeZone(): string {
  return useHydrated() ? localTimeZone() : 'UTC';
}

const clock = () => Date.now();

/** The time to count "4m ago" from: when the server rendered the page, then the reader's clock. */
export function useNow(): number {
  const renderedAt = use(RenderedAt);
  const hydrated = useHydrated();
  return hydrated || renderedAt === undefined ? clock() : renderedAt;
}

type Moment = string | null | undefined;

/** A date or time in the reader's time zone, as text. */
export function LocalTime<T extends Moment = string>({
  at,
  format,
}: {
  at: T;
  /** Another format of `@keelgate/utils` than "Jan 1, 2025". */
  format?: (at: T, timeZone: string) => string;
}) {
  const timeZone = useTimeZone();
  return format ? format(at, timeZone) : fmtDate(at ?? '', timeZone);
}

/** How long ago something was, as text. */
export function TimeAgo<T extends Moment = string>({
  at,
  format,
}: {
  at: T;
  /** Another wording than "4m ago". */
  format?: (at: T, now: number) => string;
}) {
  const now = useNow();
  return format ? format(at, now) : relativeTime(at ?? '', now);
}
