// loading.tsx — Suspense fallback for the per-principal usage drill-down.
//
// Mirrors the PrincipalUsageView layout (back link, identity header, figures, charts) so there is
// no layout shift when data arrives.

import { Grid, Skeleton, Stack } from '@keelgate/hades';
import {
  ChartCardSkeleton,
  HeaderSkeleton,
  KpiStripSkeleton,
} from '../../../_components/analytics/usage-skeletons';

export default function PrincipalUsageLoading() {
  return (
    <Stack gap="comfortable">
      {/* Back-to-analytics link */}
      <Skeleton shape="block" width="quarter" size="md" />
      <HeaderSkeleton />
      <KpiStripSkeleton />
      <Grid cols={{ base: 1, lg: 2 }} gap="comfortable">
        <ChartCardSkeleton />
        <ChartCardSkeleton />
      </Grid>
    </Stack>
  );
}
