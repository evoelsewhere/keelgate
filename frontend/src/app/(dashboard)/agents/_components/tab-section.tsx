/**
 * @tier 3 · agents-scoped. A titled part of a tab with what it holds in a line and one action at its
 * end. Used by the Evals and Memory tabs and the Memory page.
 */

import type { ReactNode } from 'react';
import { Heading, Stack, Text } from '@keelgate/hades';

export function TabSection({
  title,
  aside,
  action,
  children,
}: {
  title: string;
  aside?: string;
  action?: ReactNode;
  children: ReactNode;
}) {
  return (
    <Stack gap="snug" role="region" aria-label={title} minWidth="none">
      <Stack direction="horizontal" align="center" justify="between" gap="comfortable">
        <Stack gap="tight" minWidth="none">
          <Heading variant="label" asChild>
            <Stack role="heading" aria-level={2}>
              {title}
            </Stack>
          </Heading>
          {aside && (
            <Text size="supporting" color="muted" tabular>
              {aside}
            </Text>
          )}
        </Stack>
        {action && <Stack shrink>{action}</Stack>}
      </Stack>
      {children}
    </Stack>
  );
}
