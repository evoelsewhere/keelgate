// @vitest-environment node
import { describe, expect, it } from 'vitest';
import defaults from '../../defaults.json';
import { contrastRatio } from '../theme/contrast';

/** The tones of a factory's diagram in DESIGN.md, read from the values `tokens.css` ships. */
describe.each(['dark', 'light'] as const)('factory diagram tones in %s', (mode) => {
  const value = (name: string) =>
    (defaults[mode] as Record<string, string>)[`--hades-raw-${name}`]!;

  it('clears 4.5:1 as the text of a label on the page and on a card', () => {
    for (const tone of ['start', 'work', 'check', 'decide', 'watch', 'back'].map(
      (t) => `flow-${t}`,
    )) {
      for (const surface of ['black', '950']) {
        expect(
          contrastRatio(value(tone), value(surface)),
          `${tone} on ${surface}`,
        ).toBeGreaterThanOrEqual(4.5);
      }
    }
  });
});
