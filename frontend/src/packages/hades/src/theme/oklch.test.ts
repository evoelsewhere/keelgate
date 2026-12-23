// @vitest-environment node
import { describe, expect, it } from 'vitest';

import { toHex, toOklch } from './oklch';

describe('oklch', () => {
  it('returns the hex colour it read', () => {
    for (const hex of [
      '#0072f5',
      '#ff0000',
      '#00ff00',
      '#0b7a66',
      '#ffffff',
      '#000000',
      '#7d7d7d',
    ]) {
      expect(toHex(toOklch(hex)!)).toBe(hex);
    }
  });

  it('knows a grey', () => {
    expect(toOklch('#7d7d7d')).toMatchObject({ c: 0, h: 0 });
  });

  it('keeps lightness and hue of a colour sRGB cannot show', () => {
    const shown = toOklch(toHex({ l: 0.7, c: 0.4, h: 150 }))!;
    expect(shown.l).toBeCloseTo(0.7, 2);
    expect(shown.h).toBeCloseTo(150, 0);
    expect(shown.c).toBeLessThan(0.3);
  });

  it('is null for a value that is no colour', () => {
    expect(toOklch('teal')).toBeNull();
  });
});
