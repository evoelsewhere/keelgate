'use client';

/** @tier 3 — agents-scoped motif: the models did not load, in the builder and in Configure. */

import { Alert, Button, Stack, Text } from '@keelgate/hades';

export function ModelsFailed({ message, onRetry }: { message: string; onRetry: () => void }) {
  return (
    <Alert variant="error">
      <Stack grow>
        <Text size="supporting">Models failed to load: {message}</Text>
      </Stack>
      <Button variant="outline" size="sm" onClick={onRetry}>
        Try again
      </Button>
    </Alert>
  );
}
