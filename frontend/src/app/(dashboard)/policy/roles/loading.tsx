import { Card, Skeleton, Stack } from '@keelgate/hades';
import { PageHeader } from '@keelgate/components';

export default function RolesLoading() {
  return (
    <Stack gap="comfortable" role="status" aria-label="Loading roles" aria-busy="true">
      <PageHeader title="Roles" description="Turn the role names from sign-in into scopes." />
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
