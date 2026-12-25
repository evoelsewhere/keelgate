// The words of a pause of new runs, the same in the line on every page, the settings and the runs.

import { localTimeZone } from '@keelgate/utils';

const day = (at: Date, timeZone: string) => at.toLocaleDateString('en-CA', { timeZone });

/** When it ends: "16:30", or "Sat 09:00" on another day. */
export function pauseEnd(iso: string, now = Date.now(), timeZone = localTimeZone()): string {
  const at = new Date(iso);
  const time = at.toLocaleTimeString('en-GB', { hour: '2-digit', minute: '2-digit', timeZone });
  if (day(at, timeZone) === day(new Date(now), timeZone)) return time;
  return `${at.toLocaleDateString('en-US', { weekday: 'short', timeZone })} ${time}`;
}

/** How many runs a deployment would still cut off. */
export function atWorkWords(runs: number): string {
  if (runs === 0) return 'No run is at work any more.';
  return `${runs} ${runs === 1 ? 'run is' : 'runs are'} still at work.`;
}
