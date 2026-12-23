import { Skeleton, Stack } from '@keelgate/hades';

export default function PluginLoading() {
  return (
    <Stack gap="comfortable" role="status" aria-label="Loading the plugin">
      <Stack gap="tight">
        <Skeleton shape="line" width="quarter" size="lg" />
        <Skeleton shape="line" width="half" size="xs" />
      </Stack>
      <Skeleton shape="block" width="full" size="xl" />
    </Stack>
  );
}
