'use client';

/** @tier 3 — settings-scoped. What a theme sets, for a person who may see it and not change it. */

import type { ReactNode } from 'react';
import { BrandLogo, FactList, Stack, Text } from '@keelgate/hades';
import type { ThemeValues } from '../_types';
import { Swatch } from './colour-field';
import { ACCENT_TOKEN, asHex, greysOf, paletteOf, valueOf } from './theme-colours';
import type { ImageSlot, Mode } from './theme-document';
import { fontWords } from './theme-font-control';
import { ThemeScope } from './theme-scope';

const MODES: readonly Mode[] = ['dark', 'light'];

const GREY_WORDS = {
  neutral: 'Neutral',
  cool: 'Cool',
  warm: 'Warm',
  brand: 'Tinted by the brand',
} as const;

function Images({ values, slot, size }: { values: ThemeValues; slot: ImageSlot; size: number }) {
  const set = MODES.filter((mode) => values[slot][mode] !== undefined);
  if (set.length === 0) return 'The default';
  return (
    <Stack direction="horizontal" gap="snug" wrap>
      {set.map((mode) => (
        <ThemeScope
          key={mode}
          values={values}
          mode={mode}
          padding="snug"
          style={{
            borderRadius: 'var(--radius-md)',
            border: '1px solid var(--color-border-subtle)',
          }}
        >
          <BrandLogo
            dark={values[slot][mode]!}
            light={values[slot][mode]!}
            size={size}
            title={`On ${mode}`}
          />
        </ThemeScope>
      ))}
    </Stack>
  );
}

export function ThemeSummary({ values }: { values: ThemeValues }) {
  const palette = paletteOf(values.tokens);
  const greys = greysOf(values.tokens);
  const facts: { label: string; value: ReactNode }[] = [
    { label: 'Palette', value: palette?.name ?? 'Colours of its own' },
    {
      label: 'Accent',
      value: (
        <Stack direction="horizontal" gap="comfortable" wrap>
          {MODES.map((mode) => (
            <Stack key={mode} direction="horizontal" align="center" gap="snug">
              <Swatch colour={valueOf(values.tokens, ACCENT_TOKEN, mode)} />
              <Text as="span" size="supporting">
                {`${asHex(valueOf(values.tokens, ACCENT_TOKEN, mode))} on ${mode}`}
              </Text>
            </Stack>
          ))}
        </Stack>
      ),
    },
    { label: 'Greys', value: greys ? GREY_WORDS[greys] : 'Set by hand' },
    { label: 'Logo', value: <Images values={values} slot="logo" size={24} /> },
    { label: 'Favicon', value: <Images values={values} slot="favicon" size={20} /> },
    { label: 'Interface font', value: fontWords(values, 'fontSans') },
    { label: 'Code font', value: fontWords(values, 'fontMono') },
    ...(values.productName ? [{ label: 'Name in the theme', value: values.productName }] : []),
  ];
  return <FactList facts={facts} />;
}
