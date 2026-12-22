'use client';

/** @tier 3 — agents-scoped motif: what grants a tool beyond its own box, in the tool list. */

import { Button, Stack, Text } from '@keelgate/hades';

export function GrantNote({
  grant,
  onRemove,
}: {
  /** The scope that covers the tools. */
  grant: string;
  /** Takes the grant itself away; left out where it is removed elsewhere. */
  onRemove?: () => void;
}) {
  return (
    <Stack direction="horizontal" align="center" gap="snug" wrap>
      <Text size="caption" color="muted" style={{ overflowWrap: 'anywhere' }}>
        Granted by {grant}
      </Text>
      {onRemove && (
        <Button variant="outline" size="sm" aria-label={`Remove grant ${grant}`} onClick={onRemove}>
          Remove grant
        </Button>
      )}
    </Stack>
  );
}
