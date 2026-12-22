import { Card, MetricStrip, Show, Skeleton, Stack } from '@keelgate/hades';

const FIGURES = ['Needs attention', 'Active', 'Deliveries', 'Success', 'Dispatch'];
const figures = (labels: string[]) => labels.map((label) => ({ id: label, label, value: null }));

/**
 * The Triggers page loads sources, triggers and agent types in one server pass, so the skeleton
 * stands in for the whole surface in the page's own order: header, tabs, figures, then the rows.
 * The figures keep their labels, so nothing moves when the values arrive; a phone shows two.
 */
export default function TriggersLoading() {
  return (
    <Stack gap="comfortable" role="status" aria-label="Loading triggers" aria-busy="true">
      <Stack direction={{ base: 'vertical', lg: 'horizontal' }} justify="between" gap="comfortable">
        <Stack gap="snug" grow>
          <Skeleton shape="line" width="quarter" size="lg" />
          <Skeleton shape="line" width="half" size="xs" />
        </Stack>
        <Skeleton shape="block" width="quarter" size="md" />
      </Stack>

      <Stack gap="cozy">
        <Skeleton shape="line" width="quarter" size="md" />
        <Show above="md">
          <MetricStrip aria-label="Trigger figures" metrics={figures(FIGURES)} loading />
        </Show>
        <Show below="md">
          <MetricStrip
            aria-label="Trigger figures"
            metrics={figures(['Needs attention', 'Success'])}
            loading
          />
        </Show>
      </Stack>

      <Card>
        <Stack padding="comfortable" gap="relaxed">
          {Array.from({ length: 8 }, (_, i) => (
            <Stack key={i} direction="horizontal" align="center" justify="between" gap="relaxed">
              <Stack gap="tight" grow>
                <Skeleton shape="line" width="third" size="sm" />
                <Skeleton shape="line" width="quarter" size="xs" />
              </Stack>
              <Skeleton shape="circle" size="xs" />
            </Stack>
          ))}
        </Stack>
      </Card>
    </Stack>
  );
}
