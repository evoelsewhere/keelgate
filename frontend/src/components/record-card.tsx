/**
 * @tier 2 — App-level shared row card (no keelgate domain knowledge, but built for the keelgate
 * table-to-cards pattern). Used by: model-gateway, triggers, policy, mcp-gateway, integrations.
 *
 * The narrow-screen form of a table row: a title with a trailing status or figure, an optional
 * subtitle, and up to a handful of label/value pairs. Long values truncate. When `onClick` is
 * given the whole card is the control (role button, keyboard operable, comfortably over 40 px tall), so a tap anywhere
 * opens the record, exactly as a click on a table row does.
 */
import type { KeyboardEvent, ReactNode } from 'react';
import { Card, Stack, Text } from '@keelgate/hades';

export interface RecordCardField {
  label: string;
  value: ReactNode;
}

export interface RecordCardProps {
  /** The identifier or name. Truncates; pass a string so the full value is the tooltip. */
  title: string;
  /** Render the title in the mono face, for identifiers. */
  mono?: boolean;
  /** Before the title: a mark for the record, such as an agent's avatar. Decorative. */
  leading?: ReactNode;
  /** A line under the title, for example the type or owner. */
  subtitle?: ReactNode;
  /** Top-right: a status badge or the one figure that matters. */
  trailing?: ReactNode;
  /** Label/value pairs under the title, two per row where they fit. */
  fields?: RecordCardField[];
  /** A footer row for chips or actions. Stop click propagation inside it when `onClick` is set. */
  footer?: ReactNode;
  /** Opens the record. Omit for a static card. */
  onClick?: () => void;
  /** Accessible name when `onClick` is set, for example `View details for ${name}`. */
  label?: string;
}

export function RecordCard({
  title,
  mono = false,
  leading,
  subtitle,
  trailing,
  fields,
  footer,
  onClick,
  label,
}: RecordCardProps) {
  const body = (
    <Stack gap="snug" minWidth="none">
      <Stack direction="horizontal" align="start" justify="between" gap="snug" minWidth="none">
        {leading}
        <Stack gap="tight" minWidth="none" {...(leading !== undefined && { grow: true })}>
          <Text size="supporting" weight="emphasis" mono={mono} truncate title={title}>
            {title}
          </Text>
          {subtitle ? (
            typeof subtitle === 'string' ? (
              <Text size="caption" color="muted" truncate title={subtitle}>
                {subtitle}
              </Text>
            ) : (
              subtitle
            )
          ) : null}
        </Stack>
        {trailing ? (
          <Stack direction="horizontal" align="center">
            {trailing}
          </Stack>
        ) : null}
      </Stack>
      {fields && fields.length > 0 ? (
        <Stack direction="horizontal" wrap gap="comfortable">
          {fields.map((field) => (
            <Stack key={field.label} gap="tight" minWidth="none">
              <Text size="micro" color="subtle" transform="uppercase">
                {field.label}
              </Text>
              {typeof field.value === 'string' || typeof field.value === 'number' ? (
                <Text size="caption" truncate title={String(field.value)}>
                  {field.value}
                </Text>
              ) : (
                field.value
              )}
            </Stack>
          ))}
        </Stack>
      ) : null}
      {footer}
    </Stack>
  );

  const interactiveProps = onClick
    ? {
        role: 'button' as const,
        tabIndex: 0,
        'aria-label': label,
        onClick,
        onKeyDown: (event: KeyboardEvent<HTMLDivElement>) => {
          // Only the card itself: a key pressed on a control inside the footer is that control's.
          if (event.target !== event.currentTarget) return;
          if (event.key === 'Enter' || event.key === ' ') {
            event.preventDefault();
            onClick();
          }
        },
      }
    : {};

  return (
    <Card interactive={Boolean(onClick)} {...interactiveProps}>
      <Stack padding="comfortable">{body}</Stack>
    </Card>
  );
}

/** A stack of `RecordCard`s with the standard gap. */
export function RecordCardList({ children }: { children: ReactNode }) {
  return <Stack gap="snug">{children}</Stack>;
}
