'use client';

/**
 * @tier 3 — settings-scoped. A small, true picture of the product drawn with a theme: the console
 * and the sign-in card, each on dark and on light. It is made of the real components, holds nothing
 * to press, and reads as one image.
 */

import { useEffect, useRef, useState, type ReactNode } from 'react';
import {
  Anchor,
  BrandLogo,
  Button,
  Card,
  FormField,
  Grid,
  Heading,
  Icon,
  Input,
  NavItem,
  Stack,
  Text,
  type IconName,
} from '@keelgate/hades';
import { StatusBadge } from '@keelgate/components/status-badge';
import { defaultTheme } from '@keelgate/theme/default';
import type { ThemeValues } from '../_types';
import type { Mode } from './theme-document';
import { ThemeScope, type LoadedFonts } from './theme-scope';

const HAIRLINE = '1px solid var(--color-border-subtle)';

interface PictureProps {
  values: ThemeValues;
  fonts: LoadedFonts;
  mode: Mode;
}

/** Draws its content at `width` pixels and makes it smaller where there is less room. */
function Frame({
  values,
  fonts,
  mode,
  width,
  label,
  children,
}: PictureProps & { width: number; label: string; children: ReactNode }) {
  const box = useRef<HTMLDivElement>(null);
  const [scale, setScale] = useState(1);

  useEffect(() => {
    const element = box.current;
    if (!element || typeof ResizeObserver === 'undefined') return;
    const observer = new ResizeObserver(([entry]) => {
      if (entry) setScale(Math.min(1, entry.contentRect.width / width));
    });
    observer.observe(element);
    return () => observer.disconnect();
  }, [width]);

  return (
    <Stack
      ref={box}
      role="img"
      aria-label={label}
      minWidth="none"
      overflow="hidden"
      style={{ borderRadius: 'var(--radius-lg)', border: HAIRLINE }}
    >
      <ThemeScope
        values={values}
        mode={mode}
        fonts={fonts}
        gap="none"
        aria-hidden
        {...{ inert: true }}
        style={{ zoom: scale, height: '100%' }}
      >
        {children}
      </ThemeScope>
    </Stack>
  );
}

const NAV: { icon: IconName; label: string }[] = [
  { icon: 'bot', label: 'Agents' },
  { icon: 'play-circle', label: 'Runs' },
  { icon: 'shield-check', label: 'Policy' },
  { icon: 'settings', label: 'Settings' },
];

function Logo({ values, mode, size }: { values: ThemeValues; mode: Mode; size: number }) {
  const source = values.logo[mode] ?? defaultTheme.logo[mode];
  return <BrandLogo dark={source} light={source} size={size} />;
}

function Row({ name, status }: { name: string; status: ReactNode }) {
  return (
    <Stack
      direction="horizontal"
      align="center"
      justify="between"
      paddingInline="cozy"
      style={{ height: 36 }}
    >
      <Text as="span" size="caption">
        {name}
      </Text>
      {status}
    </Stack>
  );
}

function ConsolePicture(props: PictureProps) {
  const { values, mode } = props;
  return (
    <Frame {...props} width={520} label={`The console on ${mode}`}>
      <Stack direction="horizontal" gap="none" style={{ height: '100%' }}>
        <Stack
          gap="tight"
          padding="snug"
          shrink
          style={{ width: 136, background: 'var(--color-surface)', borderRight: HAIRLINE }}
        >
          <Stack paddingInline="snug" paddingTop="tight" paddingBottom="snug">
            <Logo values={values} mode={mode} size={20} />
          </Stack>
          {NAV.map(({ icon, label }, i) => (
            <NavItem
              key={label}
              size="sm"
              state={i === 0 ? 'active' : 'default'}
              icon={<Icon name={icon} />}
              style={{ textAlign: 'start' }}
            >
              {label}
            </NavItem>
          ))}
        </Stack>
        <Stack grow minWidth="none" gap="cozy" padding="comfortable">
          <Stack direction="horizontal" align="center" justify="between">
            <Heading variant="label">Agents</Heading>
            <Stack direction="horizontal" gap="snug">
              <Button size="xs" variant="secondary">
                Import
              </Button>
              <Button size="xs">New agent</Button>
            </Stack>
          </Stack>
          <Card divide>
            <Row name="support-triage" status={<StatusBadge status="healthy" label="Running" />} />
            <Row name="invoice-check" status={<StatusBadge status="error" label="Failed" />} />
          </Card>
          <Stack direction="horizontal" align="center" gap="cozy">
            <Stack grow minWidth="none">
              <Input compact readOnly value="Search agents" aria-label="Search" />
            </Stack>
            <Anchor size="sm" href="#">
              Read the guide
            </Anchor>
          </Stack>
        </Stack>
      </Stack>
    </Frame>
  );
}

function SignInPicture(props: PictureProps) {
  const { values, mode } = props;
  return (
    <Frame {...props} width={280} label={`The sign-in page on ${mode}`}>
      <Stack align="center" gap="cozy" padding="comfortable">
        <Logo values={values} mode={mode} size={22} />
        <Card style={{ width: '100%' }}>
          <Stack gap="cozy" padding="cozy">
            <Heading variant="label">Sign in</Heading>
            <FormField label="Work email" labelSize="xs">
              <Input compact readOnly value="dana@example.com" />
            </FormField>
            <Button size="sm">Continue</Button>
          </Stack>
        </Card>
      </Stack>
    </Frame>
  );
}

const MODES: readonly Mode[] = ['dark', 'light'];

export function ThemePicture({ values, fonts }: Omit<PictureProps, 'mode'>) {
  return (
    <Stack gap="cozy" minWidth="none">
      {MODES.map((mode) => (
        <ConsolePicture key={mode} values={values} fonts={fonts} mode={mode} />
      ))}
      <Grid cols={2} gap="cozy">
        {MODES.map((mode) => (
          <SignInPicture key={mode} values={values} fonts={fonts} mode={mode} />
        ))}
      </Grid>
    </Stack>
  );
}
