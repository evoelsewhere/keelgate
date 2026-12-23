'use client';

/**
 * @tier 3 — settings-scoped. Draws its children with a theme and a mode of their own, whatever the
 * console around them is drawn with. The tokens are inline custom properties, so nothing outside
 * changes.
 */

import { useMemo, type CSSProperties, type ReactNode } from 'react';
import { Stack, type StackProps } from '@keelgate/hades';
import defaults from '@keelgate/hades/defaults.json';
import manifest from '@keelgate/hades/manifest.json';
import { matchesFormat, type ThemeManifest } from '@keelgate/hades/theme';
import type { ThemeValues } from '../_types';
import type { FontSlot, Mode } from './theme-document';

const { tokens: TOKENS, mapping = {} } = manifest as ThemeManifest;

const SANS_TOKEN = '--hades-raw-font-sans';
const MONO_TOKEN = '--hades-raw-font-mono';

/** The fonts the product comes with, as globals.css sets them. */
const BUILT_IN_FONTS: Record<string, string> = {
  [SANS_TOKEN]: "var(--font-geist-sans, 'Geist'), ui-sans-serif, system-ui, sans-serif",
  [MONO_TOKEN]: "var(--font-geist-mono, 'Geist Mono'), ui-monospace, monospace",
};

/** The family of each font the theme loads from an address, once it is there. */
export type LoadedFonts = Partial<Record<FontSlot, string>>;

/** Every token of a mode, and the names built on them, which would keep the colours of the page. */
function scopeTokens(values: ThemeValues, mode: Mode, fonts: LoadedFonts): Record<string, string> {
  const style: Record<string, string> = {};
  for (const { name, format } of TOKENS) {
    const set = values.tokens[name]?.[mode];
    const value =
      set !== undefined && matchesFormat(format, set)
        ? set
        : (BUILT_IN_FONTS[name] ?? (defaults[mode] as Record<string, string>)[name]);
    if (value !== undefined) style[name] = value;
  }
  if (fonts.fontSans) style[SANS_TOKEN] = `"${fonts.fontSans}", ${BUILT_IN_FONTS[SANS_TOKEN]}`;
  if (fonts.fontMono) style[MONO_TOKEN] = `"${fonts.fontMono}", ${BUILT_IN_FONTS[MONO_TOKEN]}`;
  for (const [name, { tokens, derived }] of Object.entries(mapping)) {
    if (!derived && tokens.length === 1) style[name] = `var(${tokens[0]})`;
  }
  return style;
}

export interface ThemeScopeProps extends Omit<StackProps, 'className'> {
  values: ThemeValues;
  mode: Mode;
  fonts?: LoadedFonts;
  children?: ReactNode;
}

const NO_FONTS: LoadedFonts = {};

export function ThemeScope({ values, mode, fonts = NO_FONTS, style, ...props }: ThemeScopeProps) {
  const tokens = useMemo(() => scopeTokens(values, mode, fonts), [values, mode, fonts]);
  return (
    <Stack
      {...props}
      {...{ 'data-theme': mode }}
      style={{
        ...(tokens as CSSProperties),
        colorScheme: mode,
        background: 'var(--hades-raw-black)',
        color: 'var(--hades-raw-white)',
        fontFamily: `var(${SANS_TOKEN})`,
        ...style,
      }}
    />
  );
}
