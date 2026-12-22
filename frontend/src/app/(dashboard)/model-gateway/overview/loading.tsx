// loading.tsx — Suspense fallback for the Model Gateway overview page.
//
// Mirrors the OverviewTab layout (page header, six KPI tiles, traffic chart, three cards) at the
// same breakpoints, so nothing moves when the data arrives.

import { Card, CardContent, CardHeader, Grid, Skeleton, Stack } from '@keelgate/hades';

function KpiTileSkeleton() {
  return (
    <Card column>
      <CardContent padded grow>
        <Stack gap="cozy">
          <Skeleton shape="line" width="half" size="xs" />
          <Skeleton shape="line" width="third" size="lg" />
          <Skeleton shape="line" width="three-quarters" size="xs" />
        </Stack>
      </CardContent>
    </Card>
  );
}

function ListCardSkeleton() {
  return (
    <Card column>
      <CardHeader compact>
        <Skeleton shape="line" width="third" size="xs" />
      </CardHeader>
      <CardContent grow>
        <Stack gap="cozy">
          {Array.from({ length: 4 }).map((_, i) => (
            <Skeleton key={i} shape="line" width="full" size="sm" />
          ))}
        </Stack>
      </CardContent>
    </Card>
  );
}

export default function OverviewLoading() {
  return (
    <Stack gap="comfortable">
      <Stack gap="tight">
        <Skeleton shape="line" width="quarter" size="lg" />
        <Skeleton shape="line" width="half" size="xs" />
      </Stack>

      <Grid cols={{ base: 2, lg: 3 }} gap="snug">
        {Array.from({ length: 6 }).map((_, i) => (
          <KpiTileSkeleton key={i} />
        ))}
      </Grid>

      <Card column>
        <CardHeader compact>
          <Skeleton shape="line" width="third" size="xs" />
        </CardHeader>
        <CardContent>
          <Skeleton shape="block" width="full" size="xl" />
        </CardContent>
      </Card>

      <Grid cols={{ base: 1, xl: 3 }} gap="comfortable">
        {Array.from({ length: 3 }).map((_, i) => (
          <ListCardSkeleton key={i} />
        ))}
      </Grid>
    </Stack>
  );
}
