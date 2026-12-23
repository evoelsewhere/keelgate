'use client';

/**
 * @tier 3 — settings-scoped. The two fonts: the one that comes with the product, the one of each
 * visitor's system, or a file of one's own, with a line of text drawn in it.
 */

import { useState } from 'react';
import { Button, FormField, Grid, Input, SegmentedControl, Stack, Text } from '@keelgate/hades';
import type { ThemeFault, ThemeValues } from '../_types';
import { SettingGroup } from './setting-group';
import { FONT_SLOTS, faultsAt, type FontSlot, type ThemeEdit } from './theme-document';
import { Faults } from './theme-image-control';
import { ThemeScope } from './theme-scope';
import type { ThemeFonts } from './use-theme-fonts';
import { useThemeUpload } from './use-theme-upload';

type Choice = 'built-in' | 'system' | 'own';

interface FontSpec {
  slot: FontSlot;
  title: string;
  builtIn: string;
  token: string;
  /** The family list of the visitor's own system. */
  system: string;
  sample: string;
  mono: boolean;
}

const FONTS: readonly FontSpec[] = [
  {
    slot: 'fontSans',
    title: 'Interface font',
    builtIn: 'Geist',
    token: '--hades-raw-font-sans',
    system: 'system-ui, sans-serif',
    sample: 'Every agent has an owner. 0123',
    mono: false,
  },
  {
    slot: 'fontMono',
    title: 'Code font',
    builtIn: 'Geist Mono',
    token: '--hades-raw-font-mono',
    system: 'ui-monospace, monospace',
    sample: 'agents:read {} => 0O 1lI',
    mono: true,
  },
];

export interface ThemeFontControlsProps {
  values: ThemeValues;
  fonts: ThemeFonts;
  faults: readonly ThemeFault[];
  onEdit: (edits: ThemeEdit[]) => void;
}

/** The font a theme has in words, for this control and for the read-only list. */
export function fontWords(values: ThemeValues, slot: FontSlot): string {
  const spec = FONTS.find((font) => font.slot === slot)!;
  const family = values.tokens[spec.token];
  const name = family?.dark ?? family?.light;
  if (values[slot]) return 'A font file';
  if (name === spec.system) return 'The font of the system';
  return name ?? spec.builtIn;
}

function FontControl({
  spec,
  values,
  fonts,
  faults,
  onEdit,
}: ThemeFontControlsProps & { spec: FontSpec }) {
  const { slot, title, builtIn, token, system, sample, mono } = spec;
  const url = values[slot];
  const family = values.tokens[token]?.dark ?? values.tokens[token]?.light;
  const now: Choice = url ? 'own' : family ? 'system' : 'built-in';
  /** "Your own" was chosen, and no file is there yet. */
  const [wantsOwn, setWantsOwn] = useState(false);
  const [byAddress, setByAddress] = useState(false);
  const choice = wantsOwn ? 'own' : now;

  const set = (address: string | null, families: string | null) => {
    setWantsOwn(false);
    onEdit([
      { path: ['slots', FONT_SLOTS[slot]], value: address },
      ...(families === null
        ? [{ path: ['tokens', token], value: null }]
        : ['dark', 'light'].map((mode) => ({ path: ['tokens', token, mode], value: families }))),
    ]);
  };
  const upload = useThemeUpload('woff2', (address) => set(address, null));

  function choose(next: Choice) {
    upload.clear();
    if (next === 'own') setWantsOwn(!url);
    else set(null, next === 'system' ? system : null);
  }

  return (
    <Stack gap="cozy" minWidth="none" role="group" aria-label={title}>
      <Stack direction="horizontal" align="center" justify="between" gap="snug" wrap>
        <Text as="span" size="supporting" weight="emphasis">
          {title}
        </Text>
        <SegmentedControl
          aria-label={title}
          value={choice}
          onChange={(value) => choose(value as Choice)}
          options={[
            { value: 'built-in', label: builtIn },
            { value: 'system', label: 'System' },
            { value: 'own', label: 'Your own' },
          ]}
        />
      </Stack>
      <ThemeScope
        values={values}
        // The sample stands on the page itself, so it takes the page's colours.
        mode="dark"
        fonts={fonts.loaded}
        style={{ background: 'none', color: 'inherit', colorScheme: 'inherit' }}
      >
        <Text size="lead" mono={mono} truncate {...{ style: { color: 'inherit' } }}>
          {sample}
        </Text>
      </ThemeScope>
      {choice === 'own' && (
        <Stack
          gap="cozy"
          padding="cozy"
          {...upload.dropProps}
          style={{
            borderRadius: 'var(--radius-md)',
            border: `1px dashed var(--color-${upload.over ? 'foreground' : 'border'})`,
          }}
        >
          <Stack direction="horizontal" align="center" gap="snug" wrap>
            <Button variant="secondary" size="sm" disabled={upload.busy} onClick={upload.choose}>
              {upload.busy ? 'Storing…' : url ? 'Replace' : 'Choose font'}
            </Button>
            <Button
              variant="ghost"
              size="sm"
              aria-expanded={byAddress}
              onClick={() => setByAddress(!byAddress)}
            >
              Address
            </Button>
            <Text as="span" size="caption" color="muted">
              or drop a .woff2 file here, up to 2 MB
            </Text>
          </Stack>
          {byAddress && (
            <FormField label={`${title}, address`} hint="An https:// address that ends in .woff2">
              <Input
                mono
                type="url"
                value={url ?? ''}
                onChange={(e) => {
                  const address = e.target.value.trim();
                  set(address || null, null);
                  setWantsOwn(address === '');
                }}
              />
            </FormField>
          )}
        </Stack>
      )}
      <Input {...upload.inputProps} aria-label={`${title}, font file`} />
      {upload.error && (
        <Text size="supporting" color="status-error" {...{ role: 'alert' }}>
          {upload.error}
        </Text>
      )}
      {fonts.failed.includes(slot) && (
        <Text size="supporting" color="status-error" {...{ role: 'alert' }}>
          No font loads from this address. Its host has to allow other sites to use it.
        </Text>
      )}
      <Faults
        faults={[
          ...faultsAt(faults, `slots.${FONT_SLOTS[slot]}`),
          ...faultsAt(faults, `tokens.${token}`),
        ]}
      />
    </Stack>
  );
}

export function ThemeFontControls(props: ThemeFontControlsProps) {
  return (
    <SettingGroup title="Fonts">
      <Grid cols={1} gap="relaxed">
        {FONTS.map((spec) => (
          <FontControl key={spec.slot} spec={spec} {...props} />
        ))}
      </Grid>
    </SettingGroup>
  );
}
