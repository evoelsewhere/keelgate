import { Card, Skeleton, Stack } from '@keelgate/hades';

/** Stands in for the Runs page header, its filters and its first rows while the route loads. */
export default function RunsLoading() {
  return (
    <Stack gap="comfortable">
      <Stack direction="horizontal" align="center" justify="between">
        <Stack gap="tight" grow>
          <Skeleton shape="line" width="quarter" size="lg" />
          <Skeleton shape="line" width="half" size="xs" />
        </Stack>
      </Stack>
      <Skeleton shape="block" width="half" size="md" />
      <Card>
        <Stack gap="none" paddingInline="comfortable">
          {Array.from({ length: 8 }, (_, i) => (
            <Stack key={i} justify="center" style={{ height: 60 }}>
              <Skeleton shape="block" width="full" size="md" />
            </Stack>
          ))}
        </Stack>
      </Card>
    </Stack>
  );
}
