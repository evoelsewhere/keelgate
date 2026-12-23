// loading.tsx — Suspense fallback for the per-principal usage drill-down.
//
// Mirrors the PrincipalUsageView layout (back link, identity header, period row, figures, first
// chart) so there is no layout shift when data arrives.

import { Skeleton, Stack } from '@keelgate/hades';
import { HeaderSkeleton, UsageSkeleton } from '../../../_components/analytics/usage-skeletons';

export default function PrincipalUsageLoading() {
  return (
    <Stack gap="comfortable">
      {/* Back-to-callers link */}
      <Skeleton shape="block" width="quarter" size="md" />
      <HeaderSkeleton />
      <Skeleton shape="block" width="half" size="md" />
      <UsageSkeleton />
    </Stack>
  );
}
