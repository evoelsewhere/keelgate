// Suspense fallback for the budgets page: the header, the tenant cap row, the figures, the tabs and
// six rows, so nothing moves when the data arrives.

import { Card, CardContent, MetricStrip, Skeleton, Stack } from '@keelgate/hades';
import {
  HeaderSkeleton,
  ListRowsSkeleton,
  TabsSkeleton,
} from '../_components/analytics/usage-skeletons';

const FIGURES = ['Blocked', 'Near limit', 'With a budget', 'Spend this month'].map((label) => ({
  id: label,
  label,
  value: '',
}));

export default function BudgetsLoading() {
  return (
    <Stack gap="comfortable">
      <HeaderSkeleton />
      <Stack gap="snug">
        <Card>
          <CardContent padded>
            <Skeleton shape="line" width="full" size="sm" />
          </CardContent>
        </Card>
        <MetricStrip aria-label="Budget figures" metrics={FIGURES} loading />
      </Stack>
      <TabsSkeleton />
      <ListRowsSkeleton rows={6} />
    </Stack>
  );
}
