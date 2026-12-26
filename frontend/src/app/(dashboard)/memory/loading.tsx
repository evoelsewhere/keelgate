import { Card, Skeleton, Stack } from '@keelgate/hades';

/** Stands in for the Memory header and first rows while the route loads. */
export default function MemoryLoading() {
  return (
    <Stack gap="comfortable" role="status" aria-label="Loading memory" aria-busy="true">
      <Stack gap="tight">
        <Skeleton shape="line" width="quarter" size="lg" />
        <Skeleton shape="line" width="half" size="xs" />
      </Stack>
      <Card>
        <Stack gap="none" paddingInline="comfortable">
          {Array.from({ length: 5 }, (_, i) => (
            <Stack key={i} justify="center" style={{ height: 48 }}>
              <Skeleton shape="line" width="half" size="sm" />
            </Stack>
          ))}
        </Stack>
      </Card>
    </Stack>
  );
}
