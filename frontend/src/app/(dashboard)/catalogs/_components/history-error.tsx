/** @tier 3 — skills-scoped. The usage summary stays visible while history is retried. */
import { Button, Stack, Text } from '@keelgate/hades';

export function HistoryError({ retry }: { retry: () => void }) {
  return (
    <Stack role="alert" direction="horizontal" gap="snug" align="center" justify="center">
      <Text size="supporting">Run history did not load.</Text>
      <Button size="sm" variant="outline" onClick={retry}>
        Try again
      </Button>
    </Stack>
  );
}
