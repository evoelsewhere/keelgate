import { Card, CardContent, Skeleton, Stack } from '@keelgate/hades';

/** Stands in for the heading, the toolbar and ten rows while the first page loads. */
export default function EventsLoading() {
  return (
    <Stack gap="comfortable" role="status" aria-label="Loading events" aria-busy="true">
      <Stack gap="tight">
        <Skeleton shape="line" width="quarter" size="lg" />
        <Skeleton shape="line" width="half" size="xs" />
      </Stack>
      <Card column>
        <CardContent padded>
          <Stack gap="cozy">
            <Skeleton shape="block" width="half" size="md" />
            {Array.from({ length: 10 }, (_, i) => (
              <Skeleton key={i} shape="block" width="full" size="md" />
            ))}
          </Stack>
        </CardContent>
      </Card>
    </Stack>
  );
}
