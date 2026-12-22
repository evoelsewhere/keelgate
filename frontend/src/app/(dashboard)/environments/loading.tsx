import { Card, CardContent, Skeleton, Stack } from '@keelgate/hades';

/** Stands in for the Environments header and first rows while the route loads. */
export default function EnvironmentsLoading() {
  return (
    <Stack gap="comfortable" role="status" aria-label="Loading environments" aria-busy="true">
      <Stack direction="horizontal" align="center" justify="between" gap="comfortable">
        <Stack gap="tight" grow>
          <Skeleton shape="line" width="quarter" size="lg" />
          <Skeleton shape="line" width="half" size="xs" />
        </Stack>
        <Stack style={{ width: 144 }}>
          <Skeleton shape="block" width="full" size="md" />
        </Stack>
      </Stack>

      <Card column>
        <CardContent padded>
          <Stack gap="none">
            {Array.from({ length: 5 }, (_, i) => (
              <Stack key={i} justify="center" gap="snug" style={{ height: 56 }}>
                <Skeleton shape="line" width="third" size="sm" />
                <Skeleton shape="line" width="two-thirds" size="xs" />
              </Stack>
            ))}
          </Stack>
        </CardContent>
      </Card>
    </Stack>
  );
}
