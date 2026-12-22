// loading.tsx — Suspense fallback for the tenant-wide analytics page.
//
// Mirrors the AnalyticsTab layout (page header, tab strip, period controls, figures, charts) so
// there is no layout shift when data arrives.

import { Grid, Stack } from '@keelgate/hades';
import {
  ChartCardSkeleton,
  HeaderSkeleton,
  KpiStripSkeleton,
  TabsSkeleton,
} from '../_components/analytics/usage-skeletons';

export default function AnalyticsLoading() {
  return (
    <Stack gap="comfortable">
      <HeaderSkeleton />
      <TabsSkeleton />
      <KpiStripSkeleton />
      <Grid cols={{ base: 1, lg: 2 }} gap="comfortable">
        <ChartCardSkeleton />
        <ChartCardSkeleton />
      </Grid>
      <ChartCardSkeleton />
    </Stack>
  );
}
