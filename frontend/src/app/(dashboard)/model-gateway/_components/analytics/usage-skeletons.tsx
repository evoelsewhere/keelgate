/**
 * @tier 3 — model-gateway-scoped. The loading shapes shared by the gateway's `loading.tsx` files:
 * a page header, the figure strip with its first chart, a row of four figures, a chart card and a
 * stack of list rows. Nothing in a skeleton is wider than the screen it stands in for.
 */
import { Card, CardContent, CardHeader, Grid, MetricStrip, Skeleton, Stack } from '@keelgate/hades';
import { USAGE_FIGURES } from './usage-figures';

/** A page title and its one-line description. */
export function HeaderSkeleton() {
  return (
    <Stack gap="snug" role="status" aria-label="Loading">
      <Skeleton shape="line" width="third" size="lg" />
      <Skeleton shape="line" width="half" size="xs" />
    </Stack>
  );
}

/** The tab rail of a page with tabs. */
export function TabsSkeleton() {
  return <Skeleton shape="block" width="half" size="md" />;
}

/** The four headline figures. */
export function KpiStripSkeleton() {
  return (
    <Grid cols={{ base: 1, sm: 2, lg: 4 }} gap="comfortable">
      {Array.from({ length: 4 }).map((_, i) => (
        <Card key={i} column inset>
          <CardContent padded compact>
            <Stack gap="snug">
              <Skeleton shape="line" width="half" size="xs" />
              <Skeleton shape="line" width="third" size="lg" />
              <Skeleton shape="line" width="two-thirds" size="xs" />
            </Stack>
          </CardContent>
        </Card>
      ))}
    </Grid>
  );
}

/** The figure strip and the first chart of a usage page, at their final sizes. */
export function UsageSkeleton() {
  return (
    <Stack gap="comfortable" role="status" aria-label="Loading usage">
      <MetricStrip
        aria-label="Usage figures"
        loading
        metrics={USAGE_FIGURES.map((label) => ({ id: label, label, value: null }))}
      />
      <ChartCardSkeleton />
    </Stack>
  );
}

/** One chart card. */
export function ChartCardSkeleton() {
  return (
    <Card column inset>
      <CardHeader compact>
        <Skeleton shape="line" width="third" size="xs" />
      </CardHeader>
      <CardContent>
        <Skeleton shape="block" width="full" size="xl" />
      </CardContent>
    </Card>
  );
}

/** Rows of a list or table, as blocks. */
export function ListRowsSkeleton({ rows = 5 }: { rows?: number }) {
  return (
    <Stack gap="snug">
      {Array.from({ length: rows }).map((_, i) => (
        <Skeleton key={i} shape="block" width="full" size="lg" />
      ))}
    </Stack>
  );
}
