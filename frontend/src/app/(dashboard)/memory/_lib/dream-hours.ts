/** The hour of the nightly tidying: the reader picks one of their own day, and UTC is stored. */

/** The time of day in `timeZone` at which the UTC `hour` begins, such as "02:00", on the day of `now`. */
export function localHour(hour: number, timeZone: string, now: number): string {
  const at = new Date(now);
  at.setUTCHours(hour, 0, 0, 0);
  return at.toLocaleTimeString('en-GB', { hour: '2-digit', minute: '2-digit', timeZone });
}

/** Every UTC hour with its time of day for the reader, in the order of the reader's day. */
export function hourOptions(timeZone: string, now: number): { hour: number; label: string }[] {
  return Array.from({ length: 24 }, (_, hour) => ({
    hour,
    label: localHour(hour, timeZone, now),
  })).sort((a, b) => a.label.localeCompare(b.label));
}
