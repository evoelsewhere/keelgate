/**
 * @tier 3 — skills-scoped. One part of a usage report. Where the table fits it is a card with its
 * controls beside the title; on a narrower screen the title and controls stand above the rows, which
 * bring their own card.
 */

import { Card, CardHeader, Stack, Text } from '@keelgate/hades';

export function UsageSection({
  wide,
  title,
  description,
  actions,
  children,
}: {
  wide: boolean;
  title: string;
  description?: string;
  actions?: React.ReactNode;
  children: React.ReactNode;
}) {
  if (wide) {
    return (
      <Card>
        <CardHeader
          compact
          title={title}
          {...(description !== undefined && { description })}
          action={actions}
          divider
        />
        {children}
      </Card>
    );
  }
  return (
    <Stack gap="snug">
      <Stack gap="tight">
        <Text size="supporting" weight="emphasis">
          {title}
        </Text>
        {description !== undefined && (
          <Text size="caption" color="muted">
            {description}
          </Text>
        )}
      </Stack>
      {actions}
      {children}
    </Stack>
  );
}
