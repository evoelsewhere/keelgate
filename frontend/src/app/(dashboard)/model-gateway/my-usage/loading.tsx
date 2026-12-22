// loading.tsx — Suspense fallback for the personal usage page.
//
// Mirrors the MyUsageTab layout (page header, budget, period controls, figures, charts) so there
// is no layout shift when data arrives.

import { Grid, Stack } from '@keelgate/hades';
import {
  ChartCardSkeleton,
  HeaderSkeleton,
  KpiStripSkeleton,
  ListRowsSkeleton,
} from '../_components/analytics/usage-skeletons';

export default function MyUsageLoading() {
  return (
    <Stack gap="comfortable">
      <HeaderSkeleton />
      <ListRowsSkeleton rows={2} />
      <KpiStripSkeleton />
      <Grid cols={{ base: 1, lg: 2 }} gap="comfortable">
        <ChartCardSkeleton />
        <ChartCardSkeleton />
      </Grid>
    </Stack>
  );
}
