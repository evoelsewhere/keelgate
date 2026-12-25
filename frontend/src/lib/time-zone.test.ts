import { describe, expect, it } from 'vitest';
import { dayIn, daysBefore, timeZoneOf } from './time-zone';

const jar = (value?: string) => ({ get: () => (value === undefined ? undefined : { value }) });

describe('timeZoneOf', () => {
  it('reads the zone of the cookie, and none where it names none', () => {
    expect(timeZoneOf(jar('Asia/Ho_Chi_Minh'))).toBe('Asia/Ho_Chi_Minh');
    expect(timeZoneOf(jar('Mars/Olympus'))).toBeUndefined();
    expect(timeZoneOf(jar('+07:00'))).toBeUndefined();
    expect(timeZoneOf(jar())).toBeUndefined();
  });
});

describe('dayIn', () => {
  it('names the day of an instant where the reader is', () => {
    const at = Date.parse('2026-12-22T17:16:00Z');
    expect(dayIn(at, 'UTC')).toBe('2026-12-22');
    expect(dayIn(at, 'Asia/Ho_Chi_Minh')).toBe('2026-12-23');
  });
});

describe('daysBefore', () => {
  it('counts calendar days, over a clock change and a year too', () => {
    expect(daysBefore('2026-11-03', 6)).toBe('2026-10-28');
    expect(daysBefore('2027-01-02', 3)).toBe('2026-12-30');
  });
});
