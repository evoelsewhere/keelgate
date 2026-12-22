// @vitest-environment node
import { describe, expect, it } from 'vitest';
import defaults from '../../defaults.json';
import { contrastRatio } from '../theme/contrast';

/** The agent avatar colours of DESIGN.md, read from the values `tokens.css` ships. */
describe.each(['dark', 'light'] as const)('agent avatar colours in %s', (mode) => {
  const value = (name: string) =>
    (defaults[mode] as Record<string, string>)[`--hades-raw-${name}`]!;
  const bodies = [1, 2, 3, 4, 5, 6].map((n) => `avatar-${n}`);

  it('clears 3:1, the bar for a graphic, on the page and on a card', () => {
    for (const body of bodies) {
      for (const surface of ['black', '950']) {
        expect(
          contrastRatio(value(body), value(surface)),
          `${body} on ${surface}`,
        ).toBeGreaterThanOrEqual(3);
      }
    }
  });

  it('keeps the eyes readable on every body', () => {
    for (const body of bodies) {
      expect(contrastRatio(value('avatar-ink'), value(body)), body).toBeGreaterThanOrEqual(4.5);
    }
  });
});
