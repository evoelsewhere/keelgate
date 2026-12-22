// @vitest-environment node
import { describe, expect, it } from 'vitest';
import defaults from '../../defaults.json';
import { contrastRatio } from '../theme/contrast';

/** The greys of DESIGN.md's Data Visualisation, read from the values `tokens.css` ships. */
describe.each(['dark', 'light'] as const)('data visualisation greys in %s', (mode) => {
  const value = (name: string) =>
    (defaults[mode] as Record<string, string>)[`--hades-raw-${name}`]!;
  const greys = ['viz-2', 'viz-3', 'viz-4'];

  it('clears 3:1, the bar for a graphic, on the page and on a card', () => {
    for (const grey of greys) {
      for (const surface of ['black', '950']) {
        expect(
          contrastRatio(value(grey), value(surface)),
          `${grey} on ${surface}`,
        ).toBeGreaterThanOrEqual(3);
      }
    }
  });

  it('steps far enough apart to be told from each other without colour', () => {
    const steps = [...greys, 'viz-rest'].map(value);
    for (let i = 1; i < steps.length; i += 1) {
      expect(contrastRatio(steps[i - 1]!, steps[i]!), `step ${i}`).toBeGreaterThanOrEqual(1.7);
    }
  });
});
