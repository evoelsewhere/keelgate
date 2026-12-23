'use client';

/**
 * Loads the fonts of a theme that is being edited, each under a family name of its own. The names of
 * the installed theme would change the console around the preview.
 */
import { useEffect, useMemo, useState } from 'react';
import { isAssetUrl } from '@keelgate/hades/theme';
import type { ThemeValues } from '../_types';
import type { FontSlot } from './theme-document';
import type { LoadedFonts } from './theme-scope';

type State = 'ready' | 'failed';

const SLOTS: readonly FontSlot[] = ['fontSans', 'fontMono'];

let count = 0;
/** Fonts stay loaded, so that going back to one shows it at once. */
const families = new Map<string, string>();

const familyOf = (url: string): string => {
  let family = families.get(url);
  if (!family) {
    count += 1;
    family = `theme-editor-${count}`;
    families.set(url, family);
  }
  return family;
};

export interface ThemeFonts {
  loaded: LoadedFonts;
  /** The slots whose address gave no font. */
  failed: readonly FontSlot[];
}

export function useThemeFonts({ fontSans, fontMono }: ThemeValues): ThemeFonts {
  const [states, setStates] = useState<Record<string, State>>({});

  useEffect(() => {
    if (typeof FontFace === 'undefined') return;
    let current = true;
    for (const url of new Set([fontSans, fontMono])) {
      if (!url || !isAssetUrl(url) || states[url]) continue;
      const face = new FontFace(familyOf(url), `url("${url}")`);
      const settle = (state: State) => {
        if (current) setStates((all) => ({ ...all, [url]: state }));
      };
      face.load().then(
        () => {
          document.fonts.add(face);
          settle('ready');
        },
        () => settle('failed'),
      );
    }
    return () => {
      current = false;
    };
  }, [fontSans, fontMono, states]);

  return useMemo(() => {
    const urls: Partial<Record<FontSlot, string | undefined>> = { fontSans, fontMono };
    const loaded: LoadedFonts = {};
    for (const slot of SLOTS) {
      const url = urls[slot];
      if (url && states[url] === 'ready') loaded[slot] = familyOf(url);
    }
    return { loaded, failed: SLOTS.filter((slot) => states[urls[slot] ?? ''] === 'failed') };
  }, [fontSans, fontMono, states]);
}
