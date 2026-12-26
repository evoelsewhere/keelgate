import { describe, expect, it } from 'vitest';
import { formatSpan } from './run-view';

const HOUR = 3_600_000;

describe('formatSpan', () => {
  it('reads in hours and minutes under two days', () => {
    expect(formatSpan(820)).toBe('820ms');
    expect(formatSpan(245_000)).toBe('4m 05s');
    expect(formatSpan(47 * HOUR + 59 * 60_000)).toBe('47h 59m');
  });

  it('reads in days from two days on', () => {
    expect(formatSpan(48 * HOUR)).toBe('2d 0h');
    expect(formatSpan(1662 * HOUR + 39 * 60_000)).toBe('69d 6h');
  });
});
