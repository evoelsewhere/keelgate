// loading.tsx — Suspense fallback for the API keys page.
//
// Mirrors the real page (header with its action, then a card per key) so there is no layout shift
// when data arrives.

import { Card, CardContent, CardHeader, Grid, Skeleton, Stack } from '@keelgate/hades';

function KeyCardSkeleton() {
  return (
    <Card>
      <CardHeader compact>
        <Stack direction="horizontal" align="center" justify="between" gap="snug">
          <Stack direction="horizontal" align="center" gap="snug">
            <Skeleton shape="line" width="third" size="sm" />
            <Skeleton shape="line" width="quarter" size="xs" />
          </Stack>
          <Skeleton shape="block" width="quarter" size="sm" />
        </Stack>
      </CardHeader>
      <CardContent>
        <Stack gap="cozy">
          <Grid cols={{ base: 2, md: 4 }} gap="snug">
            {Array.from({ length: 4 }).map((_, i) => (
              <Stack key={i} gap="tight">
                <Skeleton shape="line" width="half" size="xs" />
                <Skeleton shape="line" width="three-quarters" size="sm" />
              </Stack>
            ))}
          </Grid>
          <Skeleton shape="block" width="half" size="sm" />
        </Stack>
      </CardContent>
    </Card>
  );
}

export default function KeysLoading() {
  return (
    <Stack gap="comfortable">
      <Stack
        direction={{ base: 'vertical', md: 'horizontal' }}
        align="start"
        justify="between"
        gap="comfortable"
      >
        <Stack gap="tight">
          <Skeleton shape="line" width="quarter" size="lg" />
          <Skeleton shape="line" width="half" size="xs" />
        </Stack>
        <Skeleton shape="block" width="quarter" size="md" />
      </Stack>

      <Stack gap="snug">
        {Array.from({ length: 3 }).map((_, i) => (
          <KeyCardSkeleton key={i} />
        ))}
      </Stack>
    </Stack>
  );
}
