import { Card, Skeleton, Stack } from '@keelgate/hades';
import { PageHeader } from '@keelgate/components';

export default function EvaluateLoading() {
  return (
    <Stack gap="comfortable" role="status" aria-label="Loading evaluate" aria-busy="true">
      <PageHeader
        title="Evaluate"
        description="Check what someone may do, with the same rules that are enforced."
      />
      {[2, 5].map((rows) => (
        <Card key={rows}>
          <Stack gap="cozy" padding="comfortable">
            {Array.from({ length: rows }, (_, i) => (
              <Skeleton key={i} shape="block" width="full" size="md" />
            ))}
          </Stack>
        </Card>
      ))}
    </Stack>
  );
}
