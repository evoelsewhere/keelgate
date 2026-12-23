import { describe, expect, it } from 'vitest';
import { ACCENT_SERIES, MAX_NAMED_SERIES, seriesStyle } from './chart-series';
import { fmtCompact, fmtPeriodTick } from './chart-format';

describe('seriesStyle', () => {
  it('draws the first series in the accent and the next three in greys', () => {
    expect(seriesStyle(0).color).toContain('--block-viz-1');
    expect(seriesStyle(0).color).toContain('--color-accent');
    for (const i of [1, 2, 3]) {
      expect(seriesStyle(i).color).toContain(`--block-viz-${i + 1}`);
      expect(seriesStyle(i).color).not.toContain('accent');
    }
  });

  it('tells series apart by dash and marker as well as colour', () => {
    const named = Array.from({ length: MAX_NAMED_SERIES }, (_, i) => seriesStyle(i));
    expect(new Set(named.map((s) => s.dash)).size).toBe(MAX_NAMED_SERIES);
    expect(new Set(named.map((s) => s.marker)).size).toBe(MAX_NAMED_SERIES);
  });

  it('shares one rest style past the named series', () => {
    expect(seriesStyle(4)).toBe(seriesStyle(7));
    expect(seriesStyle(4).color).toContain('--block-viz-rest');
  });

  it('exposes the accent for a single-series chart', () => {
    expect(ACCENT_SERIES).toBe(seriesStyle(0));
  });
});

describe('chart formats', () => {
  it('shortens a day bucket and leaves other bucket labels alone', () => {
    expect(fmtPeriodTick('2026-12-01')).toBe('Dec 1');
    expect(fmtPeriodTick('Week of 2026-12-01')).toBe('Week of 2026-12-01');
  });

  it('compacts counts', () => {
    expect(fmtCompact(950)).toBe('950');
    expect(fmtCompact(12_400)).toBe('12.4K');
    expect(fmtCompact(3_200_000)).toBe('3.2M');
  });
});
