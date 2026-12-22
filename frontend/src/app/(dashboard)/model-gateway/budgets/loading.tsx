// loading.tsx — Suspense fallback for the budgets page.
//
// Mirrors the BudgetsShell layout (page header, tab strip, tenant cap card, figures, principal
// list) so there is no layout shift when data arrives.

import { Card, CardContent, CardHeader, Skeleton, Stack } from '@keelgate/hades';
import {
  HeaderSkeleton,
  KpiStripSkeleton,
  ListRowsSkeleton,
  TabsSkeleton,
} from '../_components/analytics/usage-skeletons';

export default function BudgetsLoading() {
  return (
    <Stack gap="comfortable">
      <HeaderSkeleton />
      <TabsSkeleton />

      {/* Tenant cap card */}
      <Card column inset>
        <CardHeader compact>
          <Skeleton shape="line" width="quarter" size="xs" />
        </CardHeader>
        <CardContent>
          <Stack gap="snug">
            <Stack direction="horizontal" align="center" justify="between">
              <Skeleton shape="line" width="third" size="sm" />
              <Skeleton shape="line" width="quarter" size="sm" />
            </Stack>
            <Skeleton shape="block" width="full" size="xs" />
          </Stack>
        </CardContent>
      </Card>

      <KpiStripSkeleton />
      <ListRowsSkeleton rows={6} />
    </Stack>
  );
}
