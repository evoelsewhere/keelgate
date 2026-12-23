import { Skeleton, Stack } from '@keelgate/hades';

/** The page's shape while the plugin is read: its header, then the table of what an agent gets. */
export default function PluginLoading() {
  return (
    <Stack gap="comfortable" role="status" aria-label="Loading the plugin">
      <Stack gap="tight">
        <Skeleton shape="line" width="quarter" size="lg" />
        <Skeleton shape="line" width="half" />
        <Skeleton shape="line" width="quarter" />
      </Stack>
      <Stack gap="snug">
        <Skeleton shape="line" width="quarter" />
        <Skeleton shape="block" width="full" size="md" />
        <Skeleton shape="block" width="full" size="md" />
        <Skeleton shape="block" width="full" size="md" />
      </Stack>
      <Skeleton shape="block" width="full" size="xl" />
    </Stack>
  );
}
