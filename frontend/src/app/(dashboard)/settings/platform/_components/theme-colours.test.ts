import { describe, expect, it } from 'vitest';
import { contrastRatio, toHex, toOklch } from '@keelgate/hades/theme';
import {
  ACCENT_TOKEN,
  MODES,
  ON_ACCENT_TOKEN,
  PALETTES,
  brandEdits,
  brandOf,
  contrastIssues,
  fixEdits,
  greyEdits,
  greysOf,
  paletteOf,
  paletteTokens,
  parseHexColour,
  readable,
  valueOf,
} from './theme-colours';
import { editTheme, readTheme, type ThemeEdit } from './theme-document';

/** A colour as a theme writes it. The lint rule for colours reads literals. */
const hex = (digits: string) => `#${digits}`;

const apply = (edits: ThemeEdit[], text = '') => readTheme(editTheme(text, edits, null))!.tokens;

describe('the palettes', () => {
  it.each(PALETTES.map((p) => [p.name, p] as const))('%s reads in both modes', (_, palette) => {
    const tokens = paletteTokens(palette.id);
    expect(contrastIssues(tokens)).toEqual([]);
    expect(paletteOf(tokens)).toBe(palette);
    expect(greysOf(tokens)).toBe(palette.greys);
  });
});

describe('a brand colour', () => {
  const BRANDS = [
    'ffd400',
    '0b1f4b',
    'e8590c',
    '3fb8a0',
    'ff0000',
    '777777',
    '000000',
    'ffffff',
    '6d5a8a',
  ];

  it.each(BRANDS)('%s gives accents that read, with text that reads on them', (digits) => {
    const tokens = apply(brandEdits(hex(digits), {}));
    expect(contrastIssues(tokens)).toEqual([]);
    for (const mode of MODES) {
      const hover = valueOf(tokens, '--hades-raw-accent-300', mode);
      expect(contrastRatio(hover, valueOf(tokens, ON_ACCENT_TOKEN, mode))).toBeGreaterThan(4.5);
    }
  });

  it('is used as it is where it reads, and keeps its hue where it does not', () => {
    const yellow = hex('ffd400');
    const tokens = apply(brandEdits(yellow, {}));
    expect(tokens[ACCENT_TOKEN]?.dark).toBe(yellow);
    const light = toOklch(tokens[ACCENT_TOKEN]!.light!)!;
    expect(Math.abs(light.h - toOklch(yellow)!.h)).toBeLessThan(3);
    expect(light.l).toBeLessThan(0.6);
  });

  it('is found again from the accents, and not when the modes were set apart', () => {
    for (const digits of ['ffd400', '0b1f4b', 'e8590c']) {
      expect(brandOf(apply(brandEdits(hex(digits), {})))).toBe(hex(digits));
    }
    expect(brandOf({ [ACCENT_TOKEN]: { dark: hex('3fb8a0'), light: hex('7820bc') } })).toBeNull();
  });
});

describe('the greys', () => {
  it('keep the lightness of the default and read on themselves', () => {
    for (const greys of ['cool', 'warm', 'brand'] as const) {
      const tokens = apply(greyEdits(greys, hex('e8590c')));
      expect(contrastIssues(tokens)).toEqual([]);
      const before = toOklch(valueOf({}, '--hades-raw-500', 'dark'))!;
      const after = toOklch(valueOf(tokens, '--hades-raw-500', 'dark'))!;
      expect(after.l).toBeCloseTo(before.l, 2);
      expect(after.c).toBeGreaterThan(0.005);
    }
  });

  it('follow the brand when they are tinted by it', () => {
    const first = apply([...greyEdits('brand', hex('e8590c')), ...brandEdits(hex('e8590c'), {})]);
    expect(greysOf(first)).toBe('brand');
    const text = editTheme('', brandEdits(hex('e8590c'), {}), null);
    const tinted = editTheme(text, greyEdits('brand', hex('e8590c')), null);
    const next = readTheme(
      editTheme(tinted, brandEdits(hex('0b7a66'), readTheme(tinted)!.tokens), null),
    )!.tokens;
    expect(greysOf(next)).toBe('brand');
    expect(next['--hades-raw-500']).not.toEqual(first['--hades-raw-500']);
  });
});

describe('contrast', () => {
  it('names what is hard to read, and its fix reads', () => {
    const tokens = { [ACCENT_TOKEN]: { light: hex('ffd400') } };
    const issue = contrastIssues(tokens).find((i) => i.token === ACCENT_TOKEN)!;
    expect(issue).toMatchObject({ mode: 'light', what: 'Links and accents', min: 4.5 });
    expect(issue.ratio).toBeLessThan(2);
    const fixed = { [ACCENT_TOKEN]: { ...tokens[ACCENT_TOKEN] } };
    for (const { path, value } of fixEdits(issue, tokens)) {
      Object.assign(fixed, { [path[1]!]: { [path[2]!]: value } });
    }
    expect(contrastIssues(fixed)).toEqual([]);
  });

  it('has no fix where no lightness reads on every surface', () => {
    expect(readable(hex('808080'), [hex('000000'), hex('ffffff')], 5)).toBeNull();
  });

  it('leaves alone what the theme does not set', () => {
    expect(contrastIssues({})).toEqual([]);
  });
});

describe('a typed colour', () => {
  it.each([
    [hex('ABC'), 'aabbcc'],
    [' 0b7a66 ', '0b7a66'],
    [`${hex('0B7A66')};`, '0b7a66'],
  ])('%s is read', (input, digits) => expect(parseHexColour(input)).toBe(hex(digits)));

  it.each(['', '#12', 'teal', hex('12345')])('%s is not', (input) =>
    expect(parseHexColour(input)).toBeNull(),
  );

  it('survives the way through OKLCH', () => {
    expect(toHex(toOklch(hex('0b7a66'))!)).toBe(hex('0b7a66'));
  });
});
