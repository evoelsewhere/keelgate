'use client';

/**
 * @tier 3 — settings-scoped. One colour: a swatch that opens the browser's picker, and a field that
 * takes a typed or pasted hex value.
 */

import { useId, useState } from 'react';
import { FormField, Input, Stack } from '@keelgate/hades';
import { asHex, parseHexColour } from './theme-colours';

export interface SwatchProps {
  colour: string;
  size?: number;
}

/** A dot of a colour. What it is stands beside it in words. */
export function Swatch({ colour, size = 14 }: SwatchProps) {
  return (
    <Stack
      aria-hidden
      shrink
      style={{
        width: size,
        height: size,
        borderRadius: 'var(--radius-full)',
        background: colour,
        boxShadow: EDGE,
      }}
    />
  );
}

/** Keeps a colour apart from a surface of the same colour. */
const EDGE = 'inset 0 0 0 1px color-mix(in oklch, var(--color-foreground) 16%, transparent)';

const FOCUS = '0 0 0 2px var(--color-background), 0 0 0 4px var(--color-accent)';

export interface ColourFieldProps {
  label: string;
  value: string;
  hint?: string;
  labelSize?: 'sm' | 'xs';
  onChange: (hex: string) => void;
  /** An emptied field goes back to the default. Without it, the last colour returns. */
  onClear?: () => void;
}

export function ColourField({
  label,
  value,
  hint,
  labelSize = 'sm',
  onChange,
  onClear,
}: ColourFieldProps) {
  const pickerId = useId();
  const hex = asHex(value);
  const [draft, setDraft] = useState<string | null>(null);
  const [picking, setPicking] = useState(false);
  const [left, setLeft] = useState(false);
  // A colour set elsewhere, such as by a palette, replaces what was typed.
  const [seen, setSeen] = useState(hex);
  if (seen !== hex) {
    setSeen(hex);
    if (draft !== null && parseHexColour(draft) !== hex) setDraft(null);
  }
  const wrong = left && draft !== null && draft.trim() !== '' && parseHexColour(draft) === null;

  function type(input: string) {
    setDraft(input);
    setLeft(false);
    const colour = parseHexColour(input);
    if (colour && colour !== hex) onChange(colour);
  }

  function leave() {
    setLeft(true);
    if (draft === null) return;
    if (draft.trim() === '') onClear?.();
    if (draft.trim() === '' || parseHexColour(draft)) setDraft(null);
  }

  return (
    <FormField
      label={label}
      labelSize={labelSize}
      {...(hint !== undefined && { hint })}
      {...(wrong && { error: 'Write the colour as # and 6 digits.' })}
    >
      <Stack direction="horizontal" align="center" gap="snug">
        <Stack
          position="relative"
          shrink
          style={{
            width: 36,
            height: 36,
            borderRadius: 'var(--radius-md)',
            background: hex,
            boxShadow: picking ? FOCUS : EDGE,
          }}
        >
          <Input
            type="color"
            id={pickerId}
            aria-label={`Pick: ${label}`}
            value={hex}
            onChange={(e) => {
              setDraft(null);
              onChange(e.target.value);
            }}
            onFocus={() => setPicking(true)}
            onBlur={() => setPicking(false)}
            style={{
              position: 'absolute',
              inset: 0,
              height: '100%',
              opacity: 0,
              cursor: 'pointer',
            }}
          />
        </Stack>
        <Input
          mono
          spellCheck={false}
          autoComplete="off"
          value={draft ?? hex}
          hasError={wrong}
          onChange={(e) => type(e.target.value)}
          onBlur={leave}
        />
      </Stack>
    </FormField>
  );
}
