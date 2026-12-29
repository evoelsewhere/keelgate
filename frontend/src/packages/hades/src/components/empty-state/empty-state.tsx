/** @tier 1 — Zero keelgate domain knowledge. Could be extracted to a standalone library. */
import { Card, CardContent } from '../card';
import { Icon } from '../icon';
import type { IconName } from '../icon';
import { Stack } from '../layout';
import { Heading, Text } from '../typography';

export interface EmptyStateProps {
  icon: IconName;
  title: string;
  description: string;
  action?: React.ReactNode;
  /** Draws no card, for use inside a table or a card. */
  bare?: boolean;
  /**
   * The state is all the page holds, as when the thing it names was not found or did not load: its
   * title is then the page's `h1`. Without it the title is an `h2`, under the page's own title.
   */
  page?: boolean;
}

/** Placeholder for a list or page with nothing in it yet: icon, title, description, optional action. */
export function EmptyState({
  icon,
  title,
  description,
  action,
  bare = false,
  page = false,
}: EmptyStateProps) {
  const body = (
    <Stack
      gap="snug"
      align="center"
      textAlign="center"
      paddingBlock="comfortable"
      {...(bare && { 'data-slot': 'empty-state' })}
    >
      <Icon name={icon} size="md" container containerVariant="surface-subtle" circle />
      {/* Small on screen whatever its level. */}
      <Heading variant="label" level={page ? 1 : 2}>
        {title}
      </Heading>
      {/* A short measure, so the sentence reads in two or three lines. */}
      <Stack maxWidth="card">
        <Text size="supporting" color="muted" align="center">
          {description}
        </Text>
      </Stack>
      {action}
    </Stack>
  );
  if (bare) return body;
  return (
    <Card column data-slot="empty-state">
      <CardContent>{body}</CardContent>
    </Card>
  );
}
