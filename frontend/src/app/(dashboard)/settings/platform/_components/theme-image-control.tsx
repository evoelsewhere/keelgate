'use client';

/**
 * @tier 3 — settings-scoped. The logo or the favicon: dropped, chosen or named by address, seen at
 * once on dark and on light, with one file for both or one for each.
 */

import { useState, type ReactNode } from 'react';
import {
  BrandLogo,
  Button,
  FormField,
  Grid,
  Icon,
  Input,
  SegmentedControl,
  Stack,
  Text,
} from '@keelgate/hades';
import { useBrand } from '@keelgate/theme/brand-provider';
import type { ThemeFault, ThemeValues } from '../_types';
import { SettingGroup } from './setting-group';
import { faultsAt, type ImageSlot, type Mode, type ThemeEdit } from './theme-document';
import { ThemeScope } from './theme-scope';
import { useThemeUpload } from './use-theme-upload';

const MODES: readonly Mode[] = ['dark', 'light'];

export interface ThemeImageControlProps {
  slot: ImageSlot;
  title: string;
  hint: string;
  /** Height of the image in pixels. */
  size: number;
  values: ThemeValues;
  /** What shows where the theme has no image. */
  fallback: Record<Mode, string>;
  faults: readonly ThemeFault[];
  onEdit: (edits: ThemeEdit[]) => void;
}

interface TileProps {
  values: ThemeValues;
  mode: Mode;
  source: string;
  own: boolean;
  size: number;
  over: boolean;
  /** Drawn in place of the image alone. */
  children?: ReactNode;
}

function Tile({ values, mode, source, own, size, over, children }: TileProps) {
  /** The address that gave no image, so that another one is tried again. */
  const [broken, setBroken] = useState<string | null>(null);
  return (
    <Stack gap="snug" minWidth="none">
      <ThemeScope
        values={values}
        mode={mode}
        align="center"
        justify="center"
        padding="cozy"
        {...{ onErrorCapture: () => setBroken(source) }}
        style={{
          height: 88,
          borderRadius: 'var(--radius-md)',
          // Dashed while a file is held over it: a colour alone would not say so.
          border: over
            ? '1.5px dashed var(--color-foreground)'
            : '1px solid var(--color-border-subtle)',
        }}
      >
        {broken === source ? (
          <Text size="caption" color="status-error" align="center">
            No image at this address
          </Text>
        ) : (
          children || <BrandLogo dark={source} light={source} size={size} />
        )}
      </ThemeScope>
      <Text as="span" size="caption" color="muted">
        {`On ${mode}${own ? '' : ', the default'}`}
      </Text>
    </Stack>
  );
}

/** The favicon where it is seen: in a tab of the browser, at the size it has there. */
function BrowserTab({ source }: { source: string }) {
  const { productName } = useBrand();
  return (
    <Stack
      direction="horizontal"
      align="center"
      gap="snug"
      paddingInline="cozy"
      minWidth="none"
      style={{
        height: 34,
        width: 176,
        maxWidth: '100%',
        borderRadius: 'var(--radius-md)',
        background: 'var(--color-surface-elevated)',
      }}
    >
      <BrandLogo dark={source} light={source} size={16} />
      <Stack grow minWidth="none">
        <Text as="span" size="caption" truncate>
          {productName}
        </Text>
      </Stack>
      <Icon name="close" size="2xs" color="subtle" />
    </Stack>
  );
}

/** The ways to set the image of one target: both modes, or one of them. */
function Source({
  label,
  modes,
  current,
  onSet,
  children,
}: {
  label: string;
  modes: readonly Mode[];
  current: string | undefined;
  onSet: (modes: readonly Mode[], url: string | null) => void;
  children: (over: boolean) => ReactNode;
}) {
  const upload = useThemeUpload('svg', (url) => onSet(modes, url));
  const [byAddress, setByAddress] = useState(false);
  return (
    <Stack gap="cozy" minWidth="none" {...upload.dropProps}>
      {children(upload.over)}
      <Stack direction="horizontal" gap="snug" wrap>
        <Button variant="secondary" size="sm" disabled={upload.busy} onClick={upload.choose}>
          {upload.busy ? 'Storing…' : current ? 'Replace' : 'Choose SVG'}
        </Button>
        <Button
          variant="ghost"
          size="sm"
          aria-expanded={byAddress}
          onClick={() => setByAddress(!byAddress)}
        >
          Address
        </Button>
        {current && (
          <Button variant="ghost" size="sm" onClick={() => onSet(modes, null)}>
            Remove
          </Button>
        )}
      </Stack>
      <Input {...upload.inputProps} aria-label={`${label}, SVG file`} />
      {byAddress && (
        <FormField label={`${label}, address`} hint="An https:// address that ends in .svg">
          <Input
            mono
            type="url"
            value={current ?? ''}
            onChange={(e) => {
              upload.clear();
              onSet(modes, e.target.value.trim() || null);
            }}
          />
        </FormField>
      )}
      {upload.error && (
        <Text size="supporting" color="status-error" {...{ role: 'alert' }}>
          {upload.error}
        </Text>
      )}
    </Stack>
  );
}

export function ThemeImageControl({
  slot,
  title,
  hint,
  size,
  values,
  fallback,
  faults,
  onEdit,
}: ThemeImageControlProps) {
  const set = values[slot];
  const [apart, setApart] = useState(false);
  const each = apart || set.dark !== set.light;

  const change = (modes: readonly Mode[], url: string | null) =>
    onEdit(modes.map((mode) => ({ path: ['slots', slot, mode], value: url })));

  function split(next: boolean) {
    setApart(next);
    const one = set.dark ?? set.light;
    if (!next && one !== undefined && set.dark !== set.light) change(MODES, one);
  }

  const tile = (mode: Mode, over: boolean) => (
    <Tile
      key={mode}
      values={values}
      mode={mode}
      source={set[mode] ?? fallback[mode]}
      own={set[mode] !== undefined}
      size={size}
      over={over}
    >
      {slot === 'favicon' && <BrowserTab source={set[mode] ?? fallback[mode]} />}
    </Tile>
  );

  return (
    <SettingGroup
      title={title}
      hint={hint}
      aside={
        <SegmentedControl
          aria-label={`${title} files`}
          value={each ? 'each' : 'one'}
          onChange={(value) => split(value === 'each')}
          options={[
            { value: 'one', label: 'One for both' },
            { value: 'each', label: 'One each' },
          ]}
        />
      }
    >
      {each ? (
        <Grid cols={2} gap="cozy">
          {MODES.map((mode) => (
            <Source
              key={mode}
              label={`${title} on ${mode}`}
              modes={[mode]}
              current={set[mode]}
              onSet={change}
            >
              {(over) => tile(mode, over)}
            </Source>
          ))}
        </Grid>
      ) : (
        <Source label={title} modes={MODES} current={set.dark} onSet={change}>
          {(over) => (
            <Grid cols={2} gap="cozy">
              {MODES.map((mode) => tile(mode, over))}
            </Grid>
          )}
        </Source>
      )}
      <Faults faults={faultsAt(faults, `slots.${slot}`)} />
    </SettingGroup>
  );
}

/** What is wrong with one part, beside the control that sets it. */
export function Faults({ faults }: { faults: readonly ThemeFault[] }) {
  const messages = [...new Set(faults.map((fault) => fault.message))];
  if (messages.length === 0) return null;
  return (
    <Stack gap="tight" role="alert">
      {messages.map((message) => (
        <Text
          key={message}
          size="supporting"
          color="status-error"
          {...{ style: { overflowWrap: 'anywhere' } }}
        >
          {message}
        </Text>
      ))}
    </Stack>
  );
}
