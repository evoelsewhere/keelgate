'use client';

/**
 * @tier 2 — keelgate-domain-aware: the one look of a model, connection, server, framework or bundle
 * option. Used by: agents (builder and Configure), environments (through ConnectionCards).
 */

import type { MouseEvent, ReactNode } from 'react';
import { Stack, Text } from '@keelgate/hades';

export interface OptionRowProps {
  /** The radio or checkbox. It carries the option's name and its keyboard. */
  control: ReactNode;
  title: string;
  /** A mark between the control and the name, such as the logo of a product. */
  leading?: ReactNode;
  /** What tells the option apart, under its name. */
  detail?: ReactNode;
  /** A short figure at the end, such as a count or a price. */
  meta?: ReactNode;
  /** A control after the figure, such as the chevron that opens the option. */
  trailing?: ReactNode;
  selected: boolean;
  /** What a press anywhere else on the row does; the control does the same on its own. */
  onSelect?: () => void;
  disabled?: boolean;
  /** Why the option cannot be used, in words: "Not reachable". */
  unavailable?: string | undefined;
  /** What the row opens to, inside the same frame. */
  children?: ReactNode;
}

/** A press anywhere on a row, leaving out one on its controls, which have done their own work. */
export const rowPress = (onPress: () => void) => (event: MouseEvent<HTMLElement>) => {
  if ((event.target as HTMLElement).closest('button, input, label, a, select')) return;
  onPress();
};

export function OptionRow({
  control,
  title,
  leading,
  detail,
  meta,
  trailing,
  selected,
  onSelect,
  disabled = false,
  unavailable,
  children,
}: OptionRowProps) {
  const pressable = onSelect !== undefined && !disabled;

  return (
    <Stack
      gap="none"
      data-slot="option-row"
      data-selected={selected}
      style={{
        borderRadius: 'var(--radius-md)',
        // A border, which the row's own background cannot paint over. The chosen row's is stronger:
        // the light theme's surfaces are all white, so there the background alone does not show.
        border: `1px solid var(--color-border${selected ? '' : '-subtle'})`,
        overflow: 'hidden',
      }}
    >
      <Stack
        direction="horizontal"
        align="center"
        gap="cozy"
        paddingInline="cozy"
        paddingBlock="snug"
        {...(pressable && { onClick: rowPress(onSelect) })}
        style={{
          // A target a finger can hit.
          minHeight: 44,
          // Fills a row that a grid made taller than its words, so the chosen fill has no gap.
          ...(!children && { flex: '1 0 auto' }),
          ...(selected && { background: 'var(--color-surface-overlay)' }),
          ...(pressable && { cursor: 'pointer' }),
        }}
      >
        {control}
        {leading}
        {/* A figure that would squeeze the name goes under it. */}
        <Stack
          direction="horizontal"
          align="center"
          wrap
          grow
          minWidth="none"
          style={{ columnGap: 12, rowGap: 2 }}
        >
          <Stack gap="tight" minWidth="none" style={NAME}>
            <Text as="span" size="supporting" weight="emphasis" style={WRAP}>
              {title}
            </Text>
            {typeof detail === 'string' ? (
              <Text as="span" size="caption" color="muted" style={WRAP}>
                {detail}
              </Text>
            ) : (
              detail
            )}
          </Stack>
          {unavailable && (
            <Text as="span" size="caption" color="muted">
              {unavailable}
            </Text>
          )}
          {meta !== undefined && (
            <Text as="span" size="caption" color="muted" tabular align="end">
              {meta}
            </Text>
          )}
        </Stack>
        {trailing}
      </Stack>
      {children}
    </Stack>
  );
}

/** The name takes the room there is, and at least this much. */
const NAME = { flex: '1 1 8rem' } as const;

/** A long name or id takes the lines it needs, breaking where it must. */
const WRAP = { overflowWrap: 'anywhere' } as const;
