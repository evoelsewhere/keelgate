'use client';

/**
 * Checks a theme as the person edits it, with the validator the server uses. The server checks again
 * before it saves.
 */
import { useEffect, useState } from 'react';
import defaults from '@keelgate/hades/defaults.json';
import manifest from '@keelgate/hades/manifest.json';
import { generateThemeCss, validateTheme, type ThemeManifest } from '@keelgate/hades/theme';
import type { ThemeFault } from '../_types';

export interface ThemeCheck {
  faults: readonly ThemeFault[];
  /** What the console would be drawn with, or null for a theme with faults. */
  css: string | null;
  /** Entries this release does not know. */
  ignored: readonly string[];
}

const NOTHING: ThemeCheck = { faults: [], css: '', ignored: [] };

export async function checkTheme(text: string, release: string | null): Promise<ThemeCheck> {
  if (text.trim() === '') return NOTHING;
  const result = await validateTheme(text, {
    manifest: manifest as ThemeManifest,
    defaults,
    keelgateVersion: release,
  });
  return {
    faults: result.ok ? [] : result.errors,
    css: result.ok ? generateThemeCss(result.theme) : null,
    ignored: result.report.ignored.map((entry) => entry.name),
  };
}

/** The outcome for `text`, and until it is there the one for the text before it. */
export function useThemeCheck(text: string, release: string | null): ThemeCheck {
  const [check, setCheck] = useState<ThemeCheck>(NOTHING);
  useEffect(() => {
    let current = true;
    void checkTheme(text, release).then((next) => {
      if (current) setCheck(next);
    });
    return () => {
      current = false;
    };
  }, [text, release]);
  return check;
}
