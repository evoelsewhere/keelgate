import { describe, expect, it } from 'vitest';
import { hourOptions, localHour } from './dream-hours';

const DAY = Date.parse('2026-12-26T09:30:00Z');

describe('dream hours', () => {
  it("shows a stored hour in the reader's time zone", () => {
    expect(localHour(18, 'UTC', DAY)).toBe('18:00');
    expect(localHour(18, 'Asia/Ho_Chi_Minh', DAY)).toBe('01:00');
    expect(localHour(18, 'Asia/Kolkata', DAY)).toBe('23:30');
  });

  it("lists every hour once in the order of the reader's day, with its hour in UTC", () => {
    const options = hourOptions('Asia/Ho_Chi_Minh', DAY);
    expect(options).toHaveLength(24);
    expect(options[0]).toEqual({ hour: 17, label: '00:00' });
    expect(options.at(-1)).toEqual({ hour: 16, label: '23:00' });
  });
});
