/**
 * @tier 2 — App-level shared row (no keelgate domain knowledge, but built for the keelgate
 * table-to-cards pattern). Used by: model-gateway, triggers, policy, mcp-gateway, integrations.
 *
 * The narrow-screen form of a table row, drawn flat: a title with a trailing status or figure, an
 * optional subtitle, and one line of "label value" facts (at most three; the page picks them). The
 * rows share one card, with hairlines between them: `RecordCardList`, or `RecordList`, which uses
 * it. Long values truncate. When `onClick` is given a button lies under the whole row, so a tap
 * anywhere opens the record, exactly as a click on a table row does. The controls that the row holds
 * stand above that button and not in it, and a tap on one is its own.
 */
import { Children, type MouseEvent, type ReactNode } from 'react';
import { Button, Card, Icon, Stack, Text } from '@keelgate/hades';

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
  /** Facts under the title, in one line that wraps. */
  fields?: RecordCardField[];
  /** A footer row for chips or actions. */
  footer?: ReactNode;
  /** Opens the record. Omit for a static card. */
  onClick?: () => void;
  /** A press chooses the record instead of opening it: no chevron. */
  chooses?: boolean;
  /**
   * For a row that opens in place, with its details in `footer`: whether it is open. The chevron
   * then points down or up, the state is announced, and an open row shows its whole title.
   */
  expanded?: boolean;
  /** Accessible name when `onClick` is set, for example `View details for ${name}`. */
  label?: string;
}

const COVER = '[data-slot="record-card-open"]';
/** What takes a tap itself. A disabled control has a wrapper that says why, which can be focused. */
const CONTROLS =
  'a, button, input, select, textarea, label, summary, [role="button"], [role="switch"], [role="checkbox"], [tabindex]';

export function RecordCard({
  title,
  mono = false,
  leading,
  subtitle,
  trailing,
  fields,
  footer,
  onClick,
  chooses = false,
  expanded,
  label,
}: RecordCardProps) {
  const body = (
    <Stack
      gap="snug"
      minWidth="none"
      paddingInline="comfortable"
      paddingBlock="cozy"
      // Above the button that covers the row.
      style={{ position: 'relative' }}
    >
      <Stack direction="horizontal" align="start" justify="between" gap="snug" minWidth="none">
        {leading}
        <Stack gap="tight" grow minWidth="none">
          <Text
            size="supporting"
            weight="emphasis"
            mono={mono}
            truncate={!expanded}
            title={title}
            {...(expanded && { style: { overflowWrap: 'anywhere' } })}
          >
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
        {/* One group, so the chevron is level with a button beside it, whatever its height. */}
        {trailing || (onClick && !chooses) ? (
          <Stack direction="horizontal" align="center" gap="snug">
            {trailing ? (
              <Stack direction="horizontal" align="center">
                {trailing}
              </Stack>
            ) : null}
            {onClick && !chooses ? (
              <Stack direction="horizontal" align="center" data-slot="record-card-chevron">
                <Icon
                  name={
                    expanded === undefined
                      ? 'chevron-right'
                      : expanded
                        ? 'chevron-up'
                        : 'chevron-down'
                  }
                  size="sm"
                  color="subtle"
                />
              </Stack>
            ) : null}
          </Stack>
        ) : null}
      </Stack>
      {fields && fields.length > 0 ? (
        <Stack direction="horizontal" wrap gap="cozy">
          {fields.map((field) => (
            <Stack
              key={field.label}
              direction="horizontal"
              align="center"
              gap="tight"
              minWidth="none"
              maxWidth="full"
            >
              <Text as="span" size="caption" color="subtle">
                {field.label}
              </Text>
              {typeof field.value === 'string' || typeof field.value === 'number' ? (
                <Text as="span" size="caption" truncate title={String(field.value)}>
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

  // Everything in the row takes the tap, the button under it too, unless it is a control of its own.
  const open = (event: MouseEvent<HTMLDivElement>) => {
    const card = event.currentTarget;
    const target = event.target as Element;
    // What a menu or a dialog of the row holds is not in it.
    if (!card.contains(target)) return;
    // The panel of a tab around the card takes the focus too, and is no control of the card.
    const control = target.closest(CONTROLS);
    if (!control || !card.contains(control) || control.matches(COVER)) onClick?.();
  };

  // No fill or border of its own: the list's card holds both.
  return (
    <Card
      data-slot="record-card"
      border="none"
      transparent
      interactive={Boolean(onClick)}
      style={{ position: 'relative' }}
      {...(onClick && { onClick: open })}
    >
      {onClick && (
        <Button
          variant="ghost"
          size="tile"
          data-slot="record-card-open"
          aria-label={label ?? title}
          aria-expanded={expanded}
          // As far from the edge as its focus ring is wide, which the card would clip.
          style={{ position: 'absolute', inset: 4, height: 'auto', background: 'transparent' }}
        />
      )}
      {body}
    </Card>
  );
}

/** One card around `RecordCard` rows, with a hairline between them. */
export function RecordCardList({ children }: { children: ReactNode }) {
  return (
    <Card divide data-slot="record-card-list">
      {/* Each row is wrapped, so the hairline is not overridden by the row's own transparent border. */}
      {Children.toArray(children).map((child, index) => (
        <Stack
          key={typeof child === 'object' && 'key' in child ? child.key : index}
          minWidth="none"
        >
          {child}
        </Stack>
      ))}
    </Card>
  );
}
