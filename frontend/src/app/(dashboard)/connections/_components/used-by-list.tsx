'use client';

/** @tier 3 — connections-scoped. Promote to src/components/ if a second feature needs this. */

import { Stack, Text } from '@keelgate/hades';
import { AgentAvatar, ClampedList } from '@keelgate/components';
import type { ConnectionUsage } from '../_types';

/**
 * The agents that attach a connection, each by its mark and name. Shows as many as fit in
 * `maxRows` rows; the rest collapse into a "+N more" trigger that lists every one.
 */
export function UsedByList({
  usages,
  maxRows = 2,
}: {
  usages: readonly ConnectionUsage[];
  maxRows?: number;
}) {
  if (usages.length === 0) {
    return (
      <Text size="supporting" color="subtle">
        Not used
      </Text>
    );
  }

  return (
    <ClampedList
      items={usages}
      getKey={(usage) => usage.slug}
      renderItem={(usage) => (
        // The space after a name keeps it apart from the next agent's mark.
        <Stack
          direction="horizontal"
          align="center"
          gap="tight"
          minWidth="none"
          title={usage.name}
          style={{ paddingInlineEnd: 8 }}
        >
          <AgentAvatar slug={usage.slug} size={16} />
          <Text as="span" size="supporting" truncate>
            {usage.name}
          </Text>
        </Stack>
      )}
      noun="agents"
      maxRows={maxRows}
    />
  );
}
