import { Skeleton, Stack } from '@keelgate/hades';

/** The person's header, then the linked accounts, permissions, API keys and session cards. */
export default function ProfileLoading() {
  return (
    <Stack gap="comfortable" style={{ maxWidth: '60rem' }} aria-busy="true">
      <Stack direction="horizontal" align="center" gap="cozy">
        <Skeleton shape="circle" size="lg" />
        <Stack gap="tight" grow>
          <Skeleton shape="line" width="quarter" size="lg" />
          <Skeleton shape="line" width="half" size="xs" />
        </Stack>
      </Stack>
      {[1, 2, 3, 4].map((section) => (
        <Skeleton key={section} shape="block" width="full" size="xl" />
      ))}
    </Stack>
  );
}
