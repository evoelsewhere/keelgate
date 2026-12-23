'use client';

/**
 * @tier 3 — settings-scoped. The colours of a theme: a ready palette, or a brand colour the accents
 * of both modes come from, the greys around it, and each colour by hand for who wants that.
 */

import { useState, type ReactNode } from 'react';
import { Button, Grid, Icon, SegmentedControl, Stack, Text } from '@keelgate/hades';
import type { ThemeValues } from '../_types';
import { ColourField, Swatch } from './colour-field';
import { Fold, SettingGroup } from './setting-group';
import {
  ACCENT_TOKEN,
  BACKGROUND_TOKEN,
  BORDER_TOKEN,
  HOVER_TOKEN,
  MODES,
  MUTED_TOKEN,
  ON_ACCENT_TOKEN,
  PALETTES,
  SURFACE_TOKEN,
  TEXT_TOKEN,
  accentEdits,
  asHex,
  brandEdits,
  brandOf,
  coloursKnown,
  contrastIssues,
  fixEdits,
  greyEdits,
  greyScale,
  greysOf,
  paletteEdits,
  paletteOf,
  paletteTokens,
  valueOf,
  type ContrastIssue,
  type Greys,
  type Palette,
} from './theme-colours';
import type { Mode, ThemeEdit } from './theme-document';

type Tokens = ThemeValues['tokens'];

export interface ThemeColourControlsProps {
  tokens: Tokens;
  onEdit: (edits: ThemeEdit[]) => void;
}

// ── Palettes ─────────────────────────────────────────────────────────────────

/** Half of a swatch: a page of the palette with a button and two lines of text. */
function PaletteHalf({ tokens, mode }: { tokens: Tokens; mode: Mode }) {
  const line = (token: string, width: string) => (
    <Stack
      style={{ width, height: 3, borderRadius: 2, background: valueOf(tokens, token, mode) }}
    />
  );
  return (
    <Stack
      grow
      gap="tight"
      justify="center"
      paddingInline="snug"
      style={{ background: valueOf(tokens, BACKGROUND_TOKEN, mode) }}
    >
      <Stack
        style={{
          width: '70%',
          height: 10,
          borderRadius: 3,
          background: valueOf(tokens, ACCENT_TOKEN, mode),
        }}
      />
      {line(TEXT_TOKEN, '100%')}
      {line(MUTED_TOKEN, '60%')}
    </Stack>
  );
}

function PaletteTile({
  palette,
  selected,
  onSelect,
}: {
  palette: Palette;
  selected: boolean;
  onSelect: () => void;
}) {
  const tokens = paletteTokens(palette.id);
  return (
    <Button
      variant="ghost"
      size="tile"
      fullWidth
      aria-pressed={selected}
      onClick={onSelect}
      style={{ background: 'transparent' }}
    >
      <Stack grow gap="snug" minWidth="none">
        <Stack
          direction="horizontal"
          gap="none"
          overflow="hidden"
          style={{
            height: 48,
            borderRadius: 'var(--radius-md)',
            boxShadow: selected
              ? '0 0 0 2px var(--color-background), 0 0 0 3.5px var(--color-foreground)'
              : '0 0 0 1px var(--color-border-subtle)',
          }}
        >
          {MODES.map((mode) => (
            <PaletteHalf key={mode} tokens={tokens} mode={mode} />
          ))}
        </Stack>
        <Stack direction="horizontal" align="center" gap="tight" style={{ minHeight: 16 }}>
          <Text
            as="span"
            size="caption"
            color={selected ? 'foreground' : 'muted'}
            weight={selected ? 'emphasis' : 'regular'}
          >
            {palette.name}
          </Text>
          {selected && <Icon name="check" size="2xs" />}
        </Stack>
      </Stack>
    </Button>
  );
}

// ── Brand ────────────────────────────────────────────────────────────────────

const lightness = (tokens: Tokens, mode: Mode, brand: string): string => {
  const accent = asHex(valueOf(tokens, ACCENT_TOKEN, mode));
  if (accent === asHex(brand)) return 'as it is';
  return mode === 'dark' ? 'lighter, so that it reads' : 'darker, so that it reads';
};

/** A control and what comes of it, side by side while there is room for both. */
function Beside({ control, result }: { control: ReactNode; result: ReactNode }) {
  return (
    <Stack direction="horizontal" gap="none" wrap style={{ columnGap: 24, rowGap: 12 }}>
      <Stack minWidth="none" style={{ flex: '1 1 13rem' }}>
        {control}
      </Stack>
      <Stack gap="snug" justify="end" style={{ flex: '1 1 13rem', paddingBottom: 8 }}>
        {result}
      </Stack>
    </Stack>
  );
}

function BrandColour({ tokens, onEdit }: ThemeColourControlsProps) {
  const brand = brandOf(tokens);
  return (
    <Beside
      control={
        <ColourField
          label="Brand colour"
          value={brand ?? valueOf(tokens, ACCENT_TOKEN, 'light')}
          onChange={(hex) => onEdit(brandEdits(hex, tokens))}
        />
      }
      result={MODES.map((mode) => (
        <Stack key={mode} direction="horizontal" align="center" gap="snug">
          <Swatch colour={asHex(valueOf(tokens, ACCENT_TOKEN, mode)) || 'transparent'} />
          <Text as="span" size="caption" color="muted">
            {brand
              ? `On ${mode}: ${lightness(tokens, mode, brand)}`
              : `On ${mode}: ${asHex(valueOf(tokens, ACCENT_TOKEN, mode)) || 'not a colour'}, set by hand`}
          </Text>
        </Stack>
      ))}
    />
  );
}

// ── Greys ────────────────────────────────────────────────────────────────────

const GREYS: { value: Greys; label: string }[] = [
  { value: 'neutral', label: 'Neutral' },
  { value: 'cool', label: 'Cool' },
  { value: 'warm', label: 'Warm' },
  { value: 'brand', label: 'Brand tint' },
];

function GreyChoice({ tokens, onEdit }: ThemeColourControlsProps) {
  const greys = greysOf(tokens);
  const brand = brandOf(tokens) ?? valueOf(tokens, ACCENT_TOKEN, 'dark');
  return (
    <Beside
      control={
        <Stack gap="snug" align="start">
          <Text as="span" size="caption" color="muted">
            {`Greys${greys === null ? ', set by hand' : ''}`}
          </Text>
          <SegmentedControl
            aria-label="Greys"
            options={GREYS}
            value={greys ?? ''}
            onChange={(value) => onEdit(greyEdits(value as Greys, brand))}
          />
        </Stack>
      }
      result={
        <Stack
          direction="horizontal"
          gap="none"
          overflow="hidden"
          aria-hidden
          style={{
            height: 12,
            borderRadius: 'var(--radius-full)',
            boxShadow: '0 0 0 1px var(--color-border-subtle)',
          }}
        >
          {greyScale(tokens, 'dark').map((colour, i) => (
            <Stack key={i} grow style={{ background: colour }} />
          ))}
        </Stack>
      }
    />
  );
}

// ── Contrast ─────────────────────────────────────────────────────────────────

function Issue({ issue, onFix }: { issue: ContrastIssue; onFix: () => void }) {
  return (
    <Stack direction="horizontal" align="center" justify="between" gap="cozy" wrap>
      <Stack
        direction="horizontal"
        align="center"
        gap="snug"
        minWidth="none"
        style={{ flex: '1 1 14rem' }}
      >
        <Icon name="triangle-alert" size="xs" color="status-degraded" shrink />
        <Text size="supporting">
          {`${issue.what} ${issue.what.endsWith('s') ? 'are' : 'is'} hard to read on ${issue.mode}: the contrast is ${issue.ratio} to 1, and ${issue.min} is needed.`}
        </Text>
      </Stack>
      {issue.fix && (
        <Button variant="secondary" size="sm" onClick={onFix}>
          <Swatch colour={issue.fix} size={12} />
          {`Use ${issue.fix}`}
        </Button>
      )}
    </Stack>
  );
}

function Contrast({ tokens, onEdit }: ThemeColourControlsProps) {
  const issues = contrastIssues(tokens);
  if (issues.length === 0 && !coloursKnown(tokens)) return null;
  return (
    <Stack gap="cozy" role="status">
      {issues.length === 0 ? (
        <Stack direction="horizontal" align="center" gap="snug">
          <Icon name="check" size="xs" color="status-healthy" />
          <Text size="caption" color="muted">
            Text, links and buttons read well on dark and on light.
          </Text>
        </Stack>
      ) : (
        issues.map((issue) => (
          <Issue
            key={`${issue.token}:${issue.mode}`}
            issue={issue}
            onFix={() => onEdit(fixEdits(issue, tokens))}
          />
        ))
      )}
    </Stack>
  );
}

// ── By hand ──────────────────────────────────────────────────────────────────

const BY_HAND: { token: string; label: string }[] = [
  { token: ACCENT_TOKEN, label: 'Accent' },
  { token: HOVER_TOKEN, label: 'Accent on hover' },
  { token: ON_ACCENT_TOKEN, label: 'Text on accent' },
  { token: BACKGROUND_TOKEN, label: 'Background' },
  { token: SURFACE_TOKEN, label: 'Panels' },
  { token: BORDER_TOKEN, label: 'Borders' },
  { token: TEXT_TOKEN, label: 'Text' },
  { token: MUTED_TOKEN, label: 'Secondary text' },
];

/** A line of the list: what the colour is for, and the colour of each mode. */
const ROW = {
  display: 'grid',
  gridTemplateColumns: 'minmax(0, 1fr) 7.5rem 7.5rem',
  alignItems: 'center',
  columnGap: 8,
  minHeight: 40,
} as const;

function ByHand({ tokens, onEdit }: ThemeColourControlsProps) {
  const set = (token: string, mode: Mode, hex: string) =>
    onEdit(
      token === ACCENT_TOKEN
        ? accentEdits(hex, tokens, mode)
        : [{ path: ['tokens', token, mode], value: hex }],
    );
  return (
    <Stack gap="comfortable">
      <Text size="caption" color="muted">
        Press a dot to pick a colour, or write over its value. An emptied one goes back to the
        default.
      </Text>
      <Stack gap="none">
        <Stack style={ROW}>
          <Text as="span" size="caption" color="muted">
            Colour
          </Text>
          {MODES.map((mode) => (
            <Text key={mode} as="span" size="caption" color="muted">
              {`On ${mode}`}
            </Text>
          ))}
        </Stack>
        {BY_HAND.map(({ token, label }) => (
          <Stack
            key={token}
            style={{ ...ROW, borderTop: '1px solid var(--color-border-subtle)' }}
            role="group"
            aria-label={label}
          >
            <Text as="span" size="supporting">
              {label}
            </Text>
            {MODES.map((mode) => (
              <ColourField
                key={mode}
                quiet
                label={`${label}, ${mode}`}
                value={valueOf(tokens, token, mode)}
                onChange={(hex) => set(token, mode, hex)}
                onClear={() => onEdit([{ path: ['tokens', token, mode], value: null }])}
              />
            ))}
          </Stack>
        ))}
      </Stack>
    </Stack>
  );
}

export function ThemeColourControls({ tokens, onEdit }: ThemeColourControlsProps) {
  const [byHand, setByHand] = useState(false);
  const palette = paletteOf(tokens);
  return (
    <SettingGroup
      first
      title="Colour"
      hint="Start from a palette, or from the colour of your brand."
    >
      <Grid cols={{ base: 2, sm: 4 }} gap="comfortable" role="group" aria-label="Palettes">
        {PALETTES.map((entry) => (
          <PaletteTile
            key={entry.id}
            palette={entry}
            selected={entry === palette}
            onSelect={() => onEdit(paletteEdits(entry))}
          />
        ))}
      </Grid>
      <Stack gap="comfortable" paddingTop="snug">
        <BrandColour tokens={tokens} onEdit={onEdit} />
        <GreyChoice tokens={tokens} onEdit={onEdit} />
      </Stack>
      <Contrast tokens={tokens} onEdit={onEdit} />
      <Fold label="Adjust each colour" open={byHand} onOpenChange={setByHand}>
        <ByHand tokens={tokens} onEdit={onEdit} />
      </Fold>
    </SettingGroup>
  );
}
