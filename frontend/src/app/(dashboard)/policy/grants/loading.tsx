import { Card, Skeleton, Stack } from '@keelgate/hades';
import { PageHeader } from '@keelgate/components';

export default function GrantsLoading() {
  return (
    <Stack gap="comfortable" role="status" aria-label="Loading grants" aria-busy="true">
      <PageHeader
        title="Grants"
        description="Scopes given to one person, agent, API key or trigger."
      />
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
