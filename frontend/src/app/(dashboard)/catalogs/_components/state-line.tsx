/** @tier 3 — catalogs-scoped. A status as a small dot with words. */

import { Stack, StatusDot, Text } from '@keelgate/hades';
import type { StatusDotProps } from '@keelgate/hades';

export function StateLine({
  status,
  children,
}: {
  status: StatusDotProps['status'];
  children: React.ReactNode;
}) {
  return (
    <Stack direction="horizontal" align="baseline" gap="snug" minWidth="none">
      <StatusDot status={status} size="sm" aria-hidden />
      <Text as="span" size="caption" style={{ minWidth: 0, overflowWrap: 'anywhere' }}>
        {children}
      </Text>
    </Stack>
  );
}
