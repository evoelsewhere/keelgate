import { Card, MetricStrip, Skeleton, Stack } from '@keelgate/hades';
import { PageHeader } from '@keelgate/components';

const FIGURES = ['Last built', 'Grants', 'Roles', 'Scopes', 'Routes'];

export default function PolicyOverviewLoading() {
  return (
    <Stack gap="comfortable" role="status" aria-label="Loading policy" aria-busy="true">
      <PageHeader title="Policy" description="Who may do what in this tenant." />
      <MetricStrip
        aria-label="Policy figures"
        loading
        metrics={FIGURES.map((label) => ({ id: label, label, value: '' }))}
      />
      <Card>
        <Stack gap="cozy" padding="comfortable">
          {Array.from({ length: 5 }, (_, i) => (
            <Skeleton key={i} shape="block" width="full" size="md" />
          ))}
        </Stack>
      </Card>
    </Stack>
  );
}
