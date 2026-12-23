/** @tier 2 — keelgate-domain-aware: console items. Used by: connections, mcp-gateway, policy. */

import { Stack, StatusDot, Text } from '@keelgate/hades';
import type { ItemMeta } from '@keelgate/shared/console-items';

/**
 * What a list says beside an item's name: that a file owns it, or that it is not
 * in service yet. A console item in service says nothing.
 */
export function ItemStateWords({ item }: { item: ItemMeta | undefined }) {
  if (item?.managed_by === 'file') {
    return (
      <Text size="caption" color="subtle">
        Managed in files
      </Text>
    );
  }
  if (item?.state === 'connecting') {
    return (
      <Stack direction="horizontal" align="center" gap="tight">
        <StatusDot status="degraded" size="sm" aria-hidden />
        <Text size="caption" color="muted">
          Still connecting
        </Text>
      </Stack>
    );
  }
  return null;
}
