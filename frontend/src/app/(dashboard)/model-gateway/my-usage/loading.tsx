// loading.tsx — Suspense fallback for the personal usage page.
//
// Mirrors the MyUsageTab layout (page header, budget, period row, figures, first chart) so there
// is no layout shift when data arrives.

import { Skeleton, Stack } from '@keelgate/hades';
import {
  HeaderSkeleton,
  ListRowsSkeleton,
  UsageSkeleton,
} from '../_components/analytics/usage-skeletons';

export default function MyUsageLoading() {
  return (
    <Stack gap="comfortable">
      <HeaderSkeleton />
      <ListRowsSkeleton rows={2} />
      <Skeleton shape="block" width="half" size="md" />
      <UsageSkeleton />
    </Stack>
  );
}
