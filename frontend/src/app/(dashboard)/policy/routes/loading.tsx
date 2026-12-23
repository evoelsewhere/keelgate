import { Card, Skeleton, Stack } from '@keelgate/hades';
import { PageHeader } from '@keelgate/components';

export default function RoutesLoading() {
  return (
    <Stack gap="comfortable" role="status" aria-label="Loading routes" aria-busy="true">
      <PageHeader title="Routes" description="The scope each call to the platform needs." />
      <Card>
        <Stack gap="cozy" padding="comfortable">
          {Array.from({ length: 6 }, (_, i) => (
            <Skeleton key={i} shape="block" width="full" size="md" />
          ))}
        </Stack>
      </Card>
    </Stack>
  );
}
