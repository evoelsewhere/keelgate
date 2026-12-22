// Suspense fallback for the setup page: the header, then the three steps.

import { Skeleton, Stack } from '@keelgate/hades';

export default function SetupLoading() {
  return (
    <Stack gap="spacious" style={{ maxWidth: '48rem' }}>
      <Stack gap="snug">
        <Skeleton shape="line" width="third" size="lg" />
        <Skeleton shape="line" width="three-quarters" size="xs" />
      </Stack>
      {[1, 2, 3].map((step) => (
        <Stack key={step} direction="horizontal" gap="comfortable">
          <Skeleton shape="circle" size="xs" />
          <Stack gap="snug" grow>
            <Skeleton shape="line" width="half" size="sm" />
            <Skeleton shape="line" width="full" size="xs" />
            <Skeleton shape="block" width="full" size="lg" />
          </Stack>
        </Stack>
      ))}
    </Stack>
  );
}
