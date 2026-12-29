'use client';

/** @tier 3 — settings-scoped. One question of the theme editor, set apart by a hairline. */

import type { ReactNode } from 'react';
import {
  Button,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  Heading,
  Icon,
  Stack,
  Text,
} from '@keelgate/hades';

export interface SettingGroupProps {
  title: string;
  hint?: string;
  /** A control that belongs to the whole group, at the end of its title. */
  aside?: ReactNode;
  /** The first group stands under the heading of the setting, which sets it apart already. */
  first?: boolean;
  children: ReactNode;
}

export function SettingGroup({ title, hint, aside, first = false, children }: SettingGroupProps) {
  return (
    <Stack
      gap="comfortable"
      minWidth="none"
      paddingTop={first ? 'none' : 'relaxed'}
      paddingBottom="relaxed"
      role="group"
      aria-label={title}
      {...(!first && { style: { borderTop: '1px solid var(--color-border-subtle)' } })}
    >
      <Stack direction="horizontal" align="center" justify="between" gap="cozy" wrap>
        <Stack gap="tight" minWidth="none">
          <Heading variant="label" level={3}>
            {title}
          </Heading>
          {hint && (
            <Text size="supporting" color="muted">
              {hint}
            </Text>
          )}
        </Stack>
        {aside}
      </Stack>
      {children}
    </Stack>
  );
}

export interface FoldProps {
  label: string;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  children: ReactNode;
}

/** The part most people can leave alone. */
export function Fold({ label, open, onOpenChange, children }: FoldProps) {
  return (
    <Collapsible open={open} onOpenChange={onOpenChange}>
      <Stack direction="horizontal" style={{ marginInlineStart: -12 }}>
        <CollapsibleTrigger asChild>
          <Button type="button" variant="ghost" size="sm">
            <Icon name="chevron-right" size="2xs" rotate={open ? 90 : 0} />
            {label}
          </Button>
        </CollapsibleTrigger>
      </Stack>
      {/* It clips what it folds, so it is wider than its fields by their focus ring. */}
      <CollapsibleContent style={{ marginInline: -4 }}>
        <Stack
          gap="comfortable"
          minWidth="none"
          paddingInline="tight"
          paddingTop="cozy"
          paddingBottom="tight"
        >
          {children}
        </Stack>
      </CollapsibleContent>
    </Collapsible>
  );
}
