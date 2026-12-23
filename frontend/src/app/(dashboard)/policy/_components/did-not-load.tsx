'use client';

/** @tier 3 — policy-scoped. A card that says what did not load, and reads the page again. */

import { useRouter } from 'next/navigation';
import { Button, Card, EmptyState, Stack } from '@keelgate/hades';

export function DidNotLoad({ title, description }: { title: string; description: string }) {
  const router = useRouter();
  return (
    <Card>
      <Stack role="alert">
        <EmptyState
          bare
          icon="triangle-alert"
          title={title}
          description={description}
          action={
            <Button variant="outline" onClick={() => router.refresh()}>
              Try again
            </Button>
          }
        />
      </Stack>
    </Card>
  );
}
