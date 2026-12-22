/**
 * @tier 3 — triggers-scoped. A status as a small coloured dot beside a neutral label.
 *
 * The design language keeps status colour to the dot: the chip itself is the neutral elevated
 * surface, so a row that reports a failure never turns into a red or amber fill.
 */
import type { ComponentProps, ReactNode } from 'react';
import { Badge, StatusDot } from '@keelgate/hades';

export type StatusChipStatus = NonNullable<ComponentProps<typeof StatusDot>['status']>;

interface StatusChipProps {
  status: StatusChipStatus;
  children: ReactNode;
  /** The full wording, when the chip abbreviates it. */
  title?: string;
}

export function StatusChip({ status, children, title }: StatusChipProps) {
  return (
    <Badge variant="elevated" size="sm" shape="pill" title={title}>
      <StatusDot status={status} size="sm" />
      {children}
    </Badge>
  );
}
