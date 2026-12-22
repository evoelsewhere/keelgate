import { Card, CardContent, MetricStrip, Skeleton, Stack } from '@keelgate/hades';

/** Stands in for the Agents page header, figures and first rows while the route loads. */
export default function AgentsLoading() {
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
        aria-label="Agent figures"
        loading
        metrics={['Agents', 'Running now', 'Finished runs', 'Spend'].map((label) => ({
          id: label,
          label,
          value: null,
          hint: ' ',
        }))}
      />

      <Card column>
        <CardContent padded>
          <Stack gap="none">
            <Skeleton shape="block" width="third" size="md" />
            {Array.from({ length: 6 }, (_, i) => (
              <Stack key={i} justify="center" style={{ height: 56 }}>
                <Skeleton shape="block" width="full" size="md" />
              </Stack>
            ))}
          </Stack>
        </CardContent>
      </Card>
    </Stack>
  );
}
