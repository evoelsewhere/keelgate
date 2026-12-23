/**
 * Colours by lightness, chroma and hue, for deriving one colour from another: a step of lightness
 * looks the same in every hue. See `contrast.ts` for the values that are read.
 */
import { oklchToLinear, parseColor, type LinearRgb } from './contrast';

export interface Oklch {
  /** Lightness, 0 to 1. */
  readonly l: number;
  /** Chroma, 0 for a grey. */
  readonly c: number;
  /** Hue in degrees. */
  readonly h: number;
}

/** The OKLCH values of a hex or `oklch()` colour without its alpha, or null for any other value. */
export function toOklch(value: string): Oklch | null {
  const rgb = parseColor(value);
  if (!rgb) return null;
  const l = Math.cbrt(0.4122214708 * rgb.r + 0.5363325363 * rgb.g + 0.0514459929 * rgb.b);
  const m = Math.cbrt(0.2119034982 * rgb.r + 0.6806995451 * rgb.g + 0.1073969566 * rgb.b);
  const s = Math.cbrt(0.0883024619 * rgb.r + 0.2817188376 * rgb.g + 0.6299787005 * rgb.b);
  const a = 1.9779984951 * l - 2.428592205 * m + 0.4505937099 * s;
  const b = 0.0259040371 * l + 0.7827717662 * m - 0.808675766 * s;
  const c = Math.hypot(a, b);
  return {
    l: 0.2104542553 * l + 0.793617785 * m - 0.0040720468 * s,
    // Rounding leaves a trace of chroma in a grey, whose hue would mean nothing.
    c: c < 1e-4 ? 0 : c,
    h: c < 1e-4 ? 0 : ((Math.atan2(b, a) * 180) / Math.PI + 360) % 360,
  };
}

const EDGE = 1e-4;

const shows = ({ r, g, b }: LinearRgb): boolean =>
  [r, g, b].every((channel) => channel >= -EDGE && channel <= 1 + EDGE);

function hexChannel(linear: number): string {
  const c = Math.min(1, Math.max(0, linear));
  const srgb = c <= 0.0031308 ? 12.92 * c : 1.055 * Math.pow(c, 1 / 2.4) - 0.055;
  return Math.round(srgb * 255)
    .toString(16)
    .padStart(2, '0');
}

/** The colour as `#rrggbb`. One that sRGB cannot show loses chroma until it can, never lightness or hue. */
export function toHex({ l, c, h }: Oklch): string {
  const at = (chroma: number) => oklchToLinear(Math.min(1, Math.max(0, l)), chroma, h);
  let chroma = Math.max(0, c);
  if (!shows(at(chroma))) {
    let low = 0;
    let high = chroma;
    for (let i = 0; i < 20; i++) {
      const middle = (low + high) / 2;
      if (shows(at(middle))) low = middle;
      else high = middle;
    }
    chroma = low;
  }
  const { r, g, b } = at(chroma);
  return `#${hexChannel(r)}${hexChannel(g)}${hexChannel(b)}`;
}
