import { describe, expect, it } from 'vitest';
import { fmtCompact, fmtDurationAxis } from './chart-format';

describe('fmtCompact', () => {
  it.each([
    [
      [0, 750, 1500, 2250, 3000],
      ['0', '750', '1.5K', '2.25K', '3K'],
    ],
    [
      [0, 1_250_000, 2_500_000, 3_750_000],
      ['0', '1.25M', '2.5M', '3.75M'],
    ],
    [
      [0, 1_500_000_000, 3_000_000_000],
      ['0', '1.5B', '3B'],
    ],
  ])('writes the ticks %j in full', (ticks, labels) => {
    expect(ticks.map(fmtCompact)).toEqual(labels);
  });

  it('keeps ticks that are close together apart', () => {
    const ticks = [1000, 1025, 1050, 1075, 1100];
    expect(new Set(ticks.map(fmtCompact)).size).toBe(ticks.length);
  });
});

describe('fmtDurationAxis', () => {
  it('keeps neighbouring ticks apart above a second', () => {
    const ticks = [0, 500, 1000, 1025, 1500, 2000];
    const labels = ticks.map(fmtDurationAxis);
    expect(new Set(labels).size).toBe(ticks.length);
    expect(labels).toContain('1.5s');
    expect(labels).toContain('2s');
  });
});
