// loading.tsx — Suspense fallback for the Model Gateway overview page.
//
// Mirrors the OverviewTab layout (page header, figure strip, first chart) so nothing moves when the
// data arrives.

import { Stack } from '@keelgate/hades';
import { HeaderSkeleton, UsageSkeleton } from '../_components/analytics/usage-skeletons';

export default function OverviewLoading() {
  return (
    <Stack gap="comfortable">
      <HeaderSkeleton />
      <UsageSkeleton />
    </Stack>
  );
}
