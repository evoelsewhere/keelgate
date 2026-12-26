'use client';

/** @tier 3 — run-page-scoped. One line of the rail's Set-up: what it is and its value, opening to the rest of it. */

import { useState, type ReactNode } from 'react';
import {
  Button,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  Icon,
  Stack,
  Text,
} from '@keelgate/hades';

export function SetupRow({
  label,
  value,
  warning,
  children,
}: {
  label: string;
  value: string;
  /** Says what is wrong with it, so that a closed row does not hide it. */
  warning?: string | undefined;
  /** What the row opens to. Without it the line says it all. */
  children?: ReactNode;
}) {
  const [open, setOpen] = useState(false);
  const line = (
    <Stack
      direction="horizontal"
      align="center"
      gap="cozy"
      grow
      minWidth="none"
      style={{ minHeight: 32 }}
    >
      <Text
        as="span"
        size="supporting"
        color="muted"
        style={{ whiteSpace: 'nowrap', flexShrink: 0 }}
      >
        {label}
      </Text>{' '}
      <Stack direction="horizontal" align="center" justify="end" gap="snug" grow minWidth="none">
        {warning && (
          <Icon name="triangle-alert" size="2xs" color="status-degraded" label={warning} />
        )}{' '}
        <Text as="span" size="supporting" title={value} truncate>
          {value}
        </Text>
        {children && (
          <Icon name="chevron-right" size="2xs" color="subtle" rotate={open ? 90 : 0} label="" />
        )}
      </Stack>
    </Stack>
  );
  if (!children) return line;
  return (
    <Collapsible open={open} onOpenChange={setOpen}>
      <CollapsibleTrigger asChild>
        {/* The hover shade reaches past the text on both sides, which keeps the text in line. */}
        <Button
          variant="ghost"
          size="tile"
          style={{ width: 'calc(100% + 16px)', marginInline: -8, paddingInline: 8 }}
        >
          {line}
        </Button>
      </CollapsibleTrigger>
      {/* Wider than the text, as it cuts off the focus rings of what is in it. */}
      <CollapsibleContent style={{ marginInline: -8, paddingInline: 8 }}>
        <Stack gap="cozy" minWidth="none" style={{ padding: '4px 0 14px' }}>
          {children}
        </Stack>
      </CollapsibleContent>
    </Collapsible>
  );
}
