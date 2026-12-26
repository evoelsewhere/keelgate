/** @tier 3 — catalogs-scoped. Stands in for the library's rows and its pages while they load. */

import { Card, CardContent, Skeleton, Stack } from '@keelgate/hades';

export function LibrarySkeleton() {
  return (
    <Stack gap="comfortable" role="status" aria-label="Loading skills and plugins">
      <Card column>
        <CardContent padded>
          <Stack gap="cozy">
            {Array.from({ length: 8 }).map((_, i) => (
              <Stack key={i} direction="horizontal" gap="comfortable">
                <Skeleton shape="line" width="quarter" size="sm" />
                <Skeleton shape="line" width="half" size="sm" />
              </Stack>
            ))}
          </Stack>
        </CardContent>
      </Card>
      <Stack direction="horizontal" align="center" justify="between" gap="comfortable">
        <Skeleton shape="line" width="quarter" size="sm" />
        <Skeleton shape="block" width="third" size="md" />
      </Stack>
    </Stack>
  );
}
