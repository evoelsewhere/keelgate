'use client';

/**
 * @tier 3 — run-page-scoped. What stands in for the run before it is read: its shape while it
 * loads, and why there is none when the read failed.
 */

import Link from 'next/link';
import { Button, EmptyState, Skeleton, Stack } from '@keelgate/hades';
import { APP_ROUTES } from '@keelgate/lib/routing';
import type { RunLayout } from '../_lib/run-layout';
import { EDGE, READING_WIDTH } from '../_lib/run-styles';

export function RunLoadFailure({
  status,
  message,
  onRetry,
}: {
  /** The HTTP status of the failed read; null when the server could not be reached. */
  status: number | null;
  message: string;
  onRetry: () => void;
}) {
  // A run the caller may not read answers 404, so the two read the same.
  const missing = status === 404;
  const denied = status === 401 || status === 403;
  return (
    <Stack grow align="center" justify="center" padding="relaxed">
      <EmptyState
        icon={missing ? 'search-x' : denied ? 'lock' : 'triangle-alert'}
        title={missing ? 'Run not found' : denied ? 'Run unavailable' : 'Run did not load'}
        description={missing ? 'It may have been deleted, or you may not have access.' : message}
        action={
          <Stack direction="horizontal" gap="snug" wrap justify="center">
            {!missing && !denied && (
              <Button size="sm" onClick={onRetry}>
                Try again
              </Button>
            )}
            <Button variant="outline" size="sm" asChild>
              <Link href={APP_ROUTES.runs}>All runs</Link>
            </Button>
          </Stack>
        }
      />
    </Stack>
  );
}

const lines = (n: number) =>
  Array.from({ length: n }, (_, i) => (
    <Skeleton key={i} shape="line" width={i % 2 ? 'half' : 'three-quarters'} size="sm" />
  ));

/** A header, three thread rows and, where the page has them, the side panes. */
export function RunLoading({ layout }: { layout: RunLayout }) {
  const phone = layout === 'phone';
  return (
    <Stack
      direction="horizontal"
      gap="none"
      grow
      minWidth="none"
      role="status"
      aria-label="Loading run"
    >
      {layout === 'wide' && (
        <Stack gap="snug" padding="comfortable" shrink={false} style={{ width: 264 }}>
          {lines(5)}
        </Stack>
      )}
      <Stack grow minWidth="none" gap="none">
        <Stack
          direction="horizontal"
          align="center"
          gap="cozy"
          style={{ padding: phone ? '16px' : '22px 32px 14px', boxShadow: EDGE.bottom }}
        >
          <Skeleton shape="circle" size="lg" />
          <Stack gap="snug" grow>
            <Skeleton shape="line" width="half" size="lg" />
            <Skeleton shape="line" width="quarter" size="sm" />
          </Stack>
        </Stack>
        <Stack
          gap="relaxed"
          style={{
            width: '100%',
            maxWidth: READING_WIDTH,
            margin: '0 auto',
            padding: phone ? '20px 16px' : '28px 32px',
          }}
        >
          {Array.from({ length: 3 }, (_, i) => (
            <Skeleton key={i} shape="block" width="full" size="lg" />
          ))}
        </Stack>
      </Stack>
      {(layout === 'wide' || layout === 'laptop') && (
        <Stack gap="snug" padding="comfortable" shrink={false} style={{ width: 280 }}>
          {lines(6)}
        </Stack>
      )}
    </Stack>
  );
}
