/**
 * The colours of a theme: a family of accents from one brand colour, a tint for the greys, and what
 * keeps text readable. Lightness carries contrast, so every step is taken in OKLCH.
 */
import defaults from '@keelgate/hades/defaults.json';
import manifest from '@keelgate/hades/manifest.json';
import {
  contrastRatio,
  toHex,
  toOklch,
  type Oklch,
  type ThemeManifest,
} from '@keelgate/hades/theme';
import type { ThemeValues } from '../_types';
import type { Mode, ThemeEdit } from './theme-document';

export const MODES: readonly Mode[] = ['dark', 'light'];

type Tokens = ThemeValues['tokens'];

const raw = (name: string) => `--hades-raw-${name}`;

export const ACCENT_TOKEN = raw('accent-400');
export const HOVER_TOKEN = raw('accent-300');
export const ON_ACCENT_TOKEN = raw('accent-fg');
export const BACKGROUND_TOKEN = raw('black');
export const SURFACE_TOKEN = raw('950');
export const TEXT_TOKEN = raw('white');
export const MUTED_TOKEN = raw('300');
export const BORDER_TOKEN = raw('border');

const ACCENT_TOKENS = ['300', '400', '500', '600', 'fg'].map((step) => raw(`accent-${step}`));

/** The scale of greys, and the surfaces, texts and lines that are greys as well. */
const GREY_TOKENS = [
  ...['100', '200', '300', '400', '500', '600', '700', '800', '900', '950'],
  ...['black', 'white', 'subtle', 'border', 'control'],
].map(raw);

const SURFACE_TOKENS = ['black', '950', '900', '800'].map(raw);

/** WCAG AA for text, with room for the rounding of a hex colour. */
const READABLE = 4.6;

export const defaultValue = (token: string, mode: Mode): string =>
  (defaults[mode] as Record<string, string>)[token] ?? '';

/** The value in use: that of the theme, or the default. */
export const valueOf = (tokens: Tokens, token: string, mode: Mode): string =>
  tokens[token]?.[mode] ?? defaultValue(token, mode);

const lowest = (color: string, against: readonly string[]): number =>
  Math.min(...against.map((other) => contrastRatio(color, other) ?? 1));

/** The nearest lightness of `color` that reads on all of `against`, or null when none does. */
export function readable(color: string, against: readonly string[], min = READABLE): string | null {
  const from = toOklch(color);
  if (!from) return null;
  if (lowest(color, against) >= min) return color;
  for (let step = 0.005; step <= 1; step += 0.005) {
    for (const l of [from.l + step, from.l - step]) {
      if (l < 0 || l > 1) continue;
      const candidate = toHex({ ...from, l });
      if (lowest(candidate, against) >= min) return candidate;
    }
  }
  return null;
}

// ── Accent ───────────────────────────────────────────────────────────────────

/** Below this chroma a colour is a grey, and a brand without a hue is drawn black on white. */
const GREY_CHROMA = 0.02;

type Family = Record<string, string>;

/** Near black or white, whichever reads on the accent; the one of the mode when both do. */
function textOn(accent: string, mode: Mode): string {
  const texts = [mode, mode === 'dark' ? 'light' : 'dark'] as const;
  const [usual, other] = texts.map((m) => defaultValue(ON_ACCENT_TOKEN, m)) as [string, string];
  return lowest(usual, [accent]) >= 4.5 || lowest(other, [accent]) < 4.5 ? usual : other;
}

/** The accents of one mode from a brand colour, or null for a value that is no colour. */
function accentFamily(brand: string, tokens: Tokens, mode: Mode): Family | null {
  const base = toOklch(brand);
  if (!base) return null;
  const grey = base.c < GREY_CHROMA;
  const start = grey ? toHex({ l: mode === 'dark' ? 0.94 : 0.22, c: 0, h: 0 }) : brand;
  const surfaces = SURFACE_TOKENS.map((token) => valueOf(tokens, token, mode));
  const accent = readable(start, surfaces) ?? defaultValue(ACCENT_TOKEN, mode);
  const at = toOklch(accent)!;
  const step = (by: number) => toHex({ ...at, l: at.l + by });
  // Lighter on dark and darker on light, but the ends of the scale leave room on one side only.
  const outward = (mode === 'dark' ? 0.06 : -0.06) * (grey ? -1.6 : 1);
  const border = mode === 'dark' ? step(-0.08) : step(outward);
  return {
    [ACCENT_TOKEN]: accent,
    [HOVER_TOKEN]: step(outward),
    [raw('accent-500')]: mode === 'dark' ? border : accent,
    [raw('accent-600')]: border,
    [ON_ACCENT_TOKEN]: textOn(accent, mode),
  };
}

const edit = (token: string, mode: Mode, value: string | null): ThemeEdit => ({
  path: ['tokens', token, mode],
  value,
});

const setFamily = (family: Family, mode: Mode): ThemeEdit[] =>
  Object.entries(family).map(([token, value]) => edit(token, mode, value));

/** Sets the accents of one mode from the accent itself. */
export function accentEdits(accent: string, tokens: Tokens, mode: Mode): ThemeEdit[] {
  const family = accentFamily(accent, tokens, mode);
  return family ? setFamily({ ...family, [ACCENT_TOKEN]: accent }, mode) : [];
}

const clear = (names: readonly string[]): ThemeEdit[] =>
  names.map((token) => ({ path: ['tokens', token], value: null }));

function withEdits(tokens: Tokens, edits: readonly ThemeEdit[]): Tokens {
  const next: Tokens = { ...tokens };
  for (const { path, value } of edits) {
    const [, token, mode] = path as [string, string, Mode | undefined];
    if (mode === undefined || value === null) delete next[token];
    else next[token] = { ...next[token], [mode]: value };
  }
  return next;
}

/** Sets the accents of both modes from one brand colour. Greys that follow the brand follow it. */
export function brandEdits(brand: string, tokens: Tokens): ThemeEdit[] {
  const follows = greysOf(tokens) === 'brand';
  const greys = follows ? greyEdits('brand', brand) : [];
  const base = withEdits(tokens, greys);
  return [
    ...greys,
    ...MODES.flatMap((mode) => setFamily(accentFamily(brand, base, mode) ?? {}, mode)),
  ];
}

const close = (a: string, b: string): boolean => {
  const [x, y] = [toOklch(a), toOklch(b)];
  if (!x || !y) return false;
  return Math.abs(x.l - y.l) < 0.01 && Math.abs(x.c - y.c) < 0.015;
};

/**
 * The brand colour the accents came from, which the theme does not record: one of the two modes
 * shows it unchanged. Null when a person set the modes apart, and the default's without accents.
 */
export function brandOf(tokens: Tokens): string | null {
  const candidates = [...MODES].reverse().map((mode) => valueOf(tokens, ACCENT_TOKEN, mode));
  if (!ACCENT_TOKENS.some((token) => tokens[token])) return candidates[0]!;
  const match = candidates.find((brand) =>
    MODES.every((mode) => {
      const family = accentFamily(brand, tokens, mode);
      return family !== null && close(family[ACCENT_TOKEN]!, valueOf(tokens, ACCENT_TOKEN, mode));
    }),
  );
  return match ?? null;
}

// ── Greys ────────────────────────────────────────────────────────────────────

export type Greys = 'neutral' | 'cool' | 'warm' | 'brand';

/** Hue and strength of each tint. The brand's hue is its own. */
const TINTS: Record<Exclude<Greys, 'neutral'>, { c: number; h: number | null }> = {
  cool: { c: 0.014, h: 258 },
  warm: { c: 0.01, h: 70 },
  brand: { c: 0.02, h: null },
};

function tint(value: string, { c, h }: { c: number; h: number }): string {
  const grey = toOklch(value)!;
  // White stays white, and next to it a tint shows at a fraction of its strength.
  if (grey.l > 0.995) return value;
  return toHex({ l: grey.l, c: grey.l > 0.9 ? c * 0.4 : c, h });
}

export function greyEdits(greys: Greys, brand: string): ThemeEdit[] {
  if (greys === 'neutral') return clear(GREY_TOKENS);
  const { c, h } = TINTS[greys];
  const from = toOklch(brand);
  const hue = h ?? from?.h ?? 0;
  const strength = h === null && (from?.c ?? 0) < GREY_CHROMA ? 0 : c;
  return GREY_TOKENS.flatMap((token) =>
    MODES.map((mode) =>
      edit(token, mode, tint(defaultValue(token, mode), { c: strength, h: hue })),
    ),
  );
}

/** Which greys the theme has, or null when a person set some by hand. */
export function greysOf(tokens: Tokens): Greys | null {
  if (!GREY_TOKENS.some((token) => tokens[token])) return 'neutral';
  const accents = MODES.map((mode) => valueOf(tokens, ACCENT_TOKEN, mode));
  const has = (greys: Greys, brand: string) =>
    greyEdits(greys, brand).every(
      ({ path: [, token, mode], value }) => tokens[token!]?.[mode as Mode] === value,
    );
  if (has('cool', accents[0]!)) return 'cool';
  if (has('warm', accents[0]!)) return 'warm';
  // The hue of an accent moves a little when it is rounded, so the tint is compared by its look.
  const looksTinted = accents.some((accent) =>
    greyEdits('brand', accent).every(({ path: [, token, mode], value }) => {
      const now = tokens[token!]?.[mode as Mode];
      return now !== undefined && value !== null && near(now, value);
    }),
  );
  return looksTinted ? 'brand' : null;
}

function near(a: string, b: string): boolean {
  const [x, y] = [toOklch(a), toOklch(b)];
  if (!x || !y) return false;
  const across = (c: Oklch) => [
    c.c * Math.cos((c.h * Math.PI) / 180),
    c.c * Math.sin((c.h * Math.PI) / 180),
  ];
  const [[ax, ay], [bx, by]] = [across(x), across(y)] as [number[], number[]];
  return Math.abs(x.l - y.l) < 0.006 && Math.hypot(ax! - bx!, ay! - by!) < 0.004;
}

/** The scale of greys of one mode, darkest first, for a drawing of it. */
export const greyScale = (tokens: Tokens, mode: Mode): string[] =>
  ['black', '900', '700', '600', '500', '400', '300', '200', '100'].map((step) =>
    valueOf(tokens, raw(step), mode),
  );

// ── Palettes ─────────────────────────────────────────────────────────────────

export interface Palette {
  id: string;
  name: string;
  /** Null is the look the product comes with. */
  brand: Oklch | null;
  greys: Greys;
}

/** Ready looks. Red stays out: it is the colour of an error. */
export const PALETTES: readonly Palette[] = [
  { id: 'default', name: 'Default', brand: null, greys: 'neutral' },
  { id: 'indigo', name: 'Indigo', brand: { l: 0.56, c: 0.2, h: 277 }, greys: 'cool' },
  { id: 'violet', name: 'Violet', brand: { l: 0.55, c: 0.22, h: 300 }, greys: 'brand' },
  { id: 'berry', name: 'Berry', brand: { l: 0.56, c: 0.2, h: 350 }, greys: 'neutral' },
  { id: 'ember', name: 'Ember', brand: { l: 0.62, c: 0.17, h: 48 }, greys: 'warm' },
  { id: 'forest', name: 'Forest', brand: { l: 0.54, c: 0.13, h: 152 }, greys: 'brand' },
  { id: 'lagoon', name: 'Lagoon', brand: { l: 0.58, c: 0.1, h: 200 }, greys: 'cool' },
  { id: 'graphite', name: 'Graphite', brand: { l: 0.3, c: 0, h: 0 }, greys: 'neutral' },
];

/** Sets every accent and grey to those of the palette. Other entries of the theme stay. */
export function paletteEdits({ brand, greys }: Palette): ThemeEdit[] {
  const cleared = clear([...ACCENT_TOKENS, ...GREY_TOKENS]);
  if (!brand) return cleared;
  const hex = toHex(brand);
  const tinted = greyEdits(greys, hex);
  return [...cleared, ...tinted, ...brandEdits(hex, withEdits({}, tinted))];
}

const PALETTE_TOKENS = PALETTES.map((palette) => ({
  palette,
  tokens: withEdits({}, paletteEdits(palette)),
}));

/** The tokens a palette sets, for its swatch. */
export const paletteTokens = (id: string): Tokens =>
  PALETTE_TOKENS.find(({ palette }) => palette.id === id)?.tokens ?? {};

/** The palette whose accents and greys the theme has, or null for colours of its own. */
export function paletteOf(tokens: Tokens): Palette | null {
  const names = [...ACCENT_TOKENS, ...GREY_TOKENS];
  const match = PALETTE_TOKENS.find((entry) =>
    names.every((name) =>
      MODES.every((mode) => tokens[name]?.[mode] === entry.tokens[name]?.[mode]),
    ),
  );
  return match?.palette ?? null;
}

// ── Contrast ─────────────────────────────────────────────────────────────────

/** Text the theme makes hard to read in one mode. */
export interface ContrastIssue {
  /** The token of the text. */
  token: string;
  mode: Mode;
  /** What it colours, in words. */
  what: string;
  ratio: number;
  min: number;
  /** The nearest colour that reads, or null when the surfaces leave none. */
  fix: string | null;
}

const PAIR_WORDS: Record<string, string> = {
  'accent-foreground-on-accent': 'Text on a primary button',
  'accent-on-surfaces': 'Links and accents',
  'foreground-on-surfaces': 'Text',
  'muted-on-surfaces': 'Secondary text',
  'subtle-on-surfaces': 'Hints',
  'status-degraded-on-surfaces': 'The warning status',
  'status-error-on-surfaces': 'The error status',
  'status-healthy-on-surfaces': 'The healthy status',
  'status-pending-on-surfaces': 'The pending status',
};

const { contrast = [], mapping = {} } = manifest as ThemeManifest;

/** Whether every colour the theme sets can be read as one. */
export const coloursKnown = (tokens: Tokens): boolean =>
  [...ACCENT_TOKENS, ...GREY_TOKENS].every((token) =>
    MODES.every((mode) => toOklch(valueOf(tokens, token, mode)) !== null),
  );

/** The contrast pairs of Hades the theme fails. A pair it sets no side of is not its concern. */
export function contrastIssues(tokens: Tokens): ContrastIssue[] {
  const issues = failedPairs(tokens);
  // A readable accent brings the text on it along, so that one is not said twice.
  const accents = new Set(issues.filter((i) => i.token === ACCENT_TOKEN).map((i) => i.mode));
  return issues.filter((i) => i.token !== ON_ACCENT_TOKEN || !accents.has(i.mode));
}

function failedPairs(tokens: Tokens): ContrastIssue[] {
  return contrast.flatMap((pair) => {
    const token = mapping[pair.text]!.tokens[0]!;
    const backdrops = pair.on.map((name) => mapping[name]!.tokens[0]!);
    return MODES.flatMap((mode): ContrastIssue[] => {
      if (![token, ...backdrops].some((name) => tokens[name]?.[mode] !== undefined)) return [];
      const against = backdrops.map((name) => valueOf(tokens, name, mode));
      const value = valueOf(tokens, token, mode);
      if (!toOklch(value) || !against.every(toOklch)) return [];
      const ratio = lowest(value, against);
      if (ratio >= pair.min) return [];
      return [
        {
          token,
          mode,
          what: PAIR_WORDS[pair.id] ?? pair.id,
          // Floored: 4.496 must not read as the 4.5 that is needed.
          ratio: Math.floor(ratio * 10) / 10,
          min: pair.min,
          fix:
            token === ON_ACCENT_TOKEN
              ? textOn(against[0]!, mode)
              : readable(value, against, pair.min + 0.1),
        },
      ];
    });
  });
}

/** Sets the readable colour. The accent takes its hover and border along. */
export const fixEdits = ({ token, mode, fix }: ContrastIssue, tokens: Tokens): ThemeEdit[] =>
  fix === null
    ? []
    : token === ACCENT_TOKEN
      ? accentEdits(fix, tokens, mode)
      : [edit(token, mode, fix)];

/** A colour as a person may type or paste it, as `#rrggbb`, or null. */
export function parseHexColour(input: string): string | null {
  const digits = /^\s*#?([0-9a-f]{3}|[0-9a-f]{6})\s*;?\s*$/i.exec(input)?.[1]?.toLowerCase();
  if (!digits) return null;
  return `#${digits.length === 3 ? [...digits].map((d) => d + d).join('') : digits}`;
}

/** Any colour of a theme as `#rrggbb`, for a control that knows only those. */
export function asHex(value: string): string {
  const colour = toOklch(value);
  return parseHexColour(value) ?? (colour ? toHex(colour) : '');
}
