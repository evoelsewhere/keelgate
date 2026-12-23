import { Card, Skeleton, Stack } from '@keelgate/hades';
import { PageHeader } from '@keelgate/components';

export default function VocabularyLoading() {
  return (
    <Stack gap="comfortable" role="status" aria-label="Loading vocabulary" aria-busy="true">
      <PageHeader title="Vocabulary" description="The scopes that grants and roles can use." />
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
