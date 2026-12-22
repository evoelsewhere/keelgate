import { Card, CardContent, MetricStrip, Skeleton, Stack } from '@keelgate/hades';
import { QUICK_FILTERS } from './_types';

/** Stands in for the Runs page header, its figures and its first rows while the route loads. */
export default function RunsLoading() {
  return (
    <Stack gap="comfortable">
      <Stack direction="horizontal" align="center" justify="between">
        <Stack gap="tight">
          <Skeleton shape="line" width="quarter" size="lg" />
          <Skeleton shape="line" width="half" size="xs" />
        </Stack>
        <Skeleton shape="block" width="quarter" size="sm" />
      </Stack>
      <MetricStrip
        aria-label="Runs by state"
        loading
        metrics={QUICK_FILTERS.map(({ value, label }) => ({
          id: value,
          label,
          value: null,
          ...((value === 'waiting' || value === 'active') && { hint: ' ' }),
        }))}
      />
      <Card column>
        <CardContent padded>
          <Stack gap="none">
            {Array.from({ length: 8 }, (_, i) => (
              <Stack key={i} justify="center" style={{ height: 44 }}>
                <Skeleton shape="block" width="full" size="md" />
              </Stack>
            ))}
          </Stack>
        </CardContent>
      </Card>
    </Stack>
  );
}
