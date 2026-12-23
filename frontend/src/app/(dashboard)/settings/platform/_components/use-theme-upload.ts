'use client';

/** Takes a file that was dropped or chosen, stores it for the theme and says what went wrong. */
import { useRef, useState, type ChangeEvent, type DragEvent } from 'react';
import { MAX_FONT_BYTES, MAX_SVG_BYTES } from '@keelgate/lib/theme-assets';
import { uploadThemeFile } from '../_services/settings-api';

export type FileKind = 'svg' | 'woff2';

const KINDS: Record<FileKind, { max: number; wrong: string; large: string }> = {
  svg: {
    max: MAX_SVG_BYTES,
    wrong: 'This is no SVG. Export the image as an .svg file.',
    large: 'The SVG is larger than 200 KB. Export it without embedded pictures.',
  },
  woff2: {
    max: MAX_FONT_BYTES,
    wrong: 'This is no .woff2 font. Convert it to .woff2 first.',
    large: 'The font is larger than 2 MB. Take one with fewer characters.',
  },
};

export interface ThemeUpload {
  busy: boolean;
  error: string | null;
  /** A file is held over the target. */
  over: boolean;
  /** Opens the browser's file dialog. */
  choose: () => void;
  /** For the element files are dropped on. */
  dropProps: {
    onDragOver: (e: DragEvent) => void;
    onDragLeave: (e: DragEvent) => void;
    onDrop: (e: DragEvent) => void;
  };
  /** For the hidden file input. */
  inputProps: {
    ref: React.RefObject<HTMLInputElement | null>;
    type: 'file';
    hidden: true;
    accept: string;
    onChange: (e: ChangeEvent<HTMLInputElement>) => void;
  };
  clear: () => void;
}

export function useThemeUpload(kind: FileKind, onStored: (url: string) => void): ThemeUpload {
  const input = useRef<HTMLInputElement>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [over, setOver] = useState(false);

  async function take(file: File | undefined) {
    if (!file || busy) return;
    const { max, wrong, large } = KINDS[kind];
    if (!file.name.toLowerCase().endsWith(`.${kind}`)) return setError(wrong);
    if (file.size > max) return setError(large);
    setError(null);
    setBusy(true);
    const res = await uploadThemeFile(file);
    setBusy(false);
    if (res.ok) onStored(res.data.url);
    else setError(res.message);
  }

  return {
    busy,
    error,
    over,
    choose: () => input.current?.click(),
    dropProps: {
      onDragOver: (e) => {
        e.preventDefault();
        setOver(true);
      },
      onDragLeave: (e) => {
        if (!e.currentTarget.contains(e.relatedTarget as Node | null)) setOver(false);
      },
      onDrop: (e) => {
        e.preventDefault();
        setOver(false);
        void take(e.dataTransfer.files[0]);
      },
    },
    inputProps: {
      ref: input,
      type: 'file',
      hidden: true,
      accept: `.${kind}`,
      onChange: (e) => {
        const file = e.currentTarget.files?.[0];
        void take(file);
        // The same file can then be chosen again.
        e.currentTarget.value = '';
      },
    },
    clear: () => setError(null),
  };
}
