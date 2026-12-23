// loading.tsx — Suspense fallback for the tenant-wide analytics page.
//
// Mirrors the AnalyticsTab layout (page header, tab strip, period row, figures, first chart) so
// there is no layout shift when data arrives.

import { Skeleton, Stack } from '@keelgate/hades';
import {
  HeaderSkeleton,
  TabsSkeleton,
  UsageSkeleton,
} from '../_components/analytics/usage-skeletons';

export default function AnalyticsLoading() {
  return (
    <Stack gap="comfortable">
      <HeaderSkeleton />
      <TabsSkeleton />
      <Skeleton shape="block" width="half" size="md" />
      <UsageSkeleton />
    </Stack>
  );
}
