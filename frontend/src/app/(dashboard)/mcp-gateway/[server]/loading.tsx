import { Skeleton, Stack } from '@keelgate/hades';

/** The header, the connect block and the tool groups, as the page draws them. */
export default function McpServerDetailLoading() {
  return (
    <Stack gap="relaxed" aria-busy="true">
      <Stack direction="horizontal" align="start" gap="cozy">
        <Skeleton shape="circle" size="lg" />
        <Stack gap="tight" grow>
          <Skeleton shape="line" width="third" size="lg" />
          <Skeleton shape="line" width="half" size="xs" />
          <Skeleton shape="line" width="quarter" size="xs" />
        </Stack>
      </Stack>
      <Skeleton shape="block" width="full" size="xl" />
      <Stack gap="snug">
        {[1, 2, 3, 4].map((group) => (
          <Skeleton key={group} shape="block" width="full" size="md" />
        ))}
      </Stack>
    </Stack>
  );
}
