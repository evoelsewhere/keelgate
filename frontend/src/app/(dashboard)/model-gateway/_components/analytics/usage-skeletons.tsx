/**
 * @tier 3 — model-gateway-scoped. The loading shapes shared by the usage pages' `loading.tsx`:
 * a page header, a row of four figures, a chart card and a stack of list rows. They stay one
 * column on a phone, so nothing in a skeleton is wider than the screen it stands in for.
 */
import { Card, CardContent, CardHeader, Grid, Skeleton, Stack } from '@keelgate/hades';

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
