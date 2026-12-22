import { Card, CardContent, MetricStrip, Skeleton, Stack } from '@keelgate/hades';

/** Stands in for the agent's header, tabs, figures and first cards while the route loads. */
export default function AgentDetailLoading() {
  return (
    <Stack gap="comfortable">
      <Stack direction="horizontal" align="start" gap="cozy">
        <Skeleton shape="circle" size="lg" />
        <Stack gap="tight" grow>
          <Skeleton shape="line" width="quarter" size="lg" />
          <Skeleton shape="line" width="half" size="xs" />
        </Stack>
      </Stack>

      <Stack direction="horizontal" gap="snug" maxWidth="card">
        {Array.from({ length: 4 }, (_, i) => (
          <Skeleton key={i} shape="block" width="quarter" size="md" />
        ))}
      </Stack>

      <MetricStrip
        aria-label="Run and usage figures"
        loading
        metrics={['Runs', 'Success', 'Median time', 'Tokens', 'Spend'].map((label) => ({
          id: label,
          label,
          value: null,
          hint: ' ',
        }))}
      />

      {Array.from({ length: 2 }, (_, card) => (
        <Card key={card} column>
          <CardContent padded>
            <Stack gap="snug">
              <Skeleton shape="line" width="quarter" size="sm" />
              <Skeleton shape="line" width="full" size="sm" />
              <Skeleton shape="line" width="three-quarters" size="sm" />
              <Skeleton shape="line" width="half" size="sm" />
            </Stack>
          </CardContent>
        </Card>
      ))}
    </Stack>
  );
}
