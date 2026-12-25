'use client';

/** @tier 3 — run-page-scoped. Running a failed run again, and the line that names the run it repeats. */

import { useState } from 'react';
import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { Anchor, Button, Icon, Stack, Text } from '@keelgate/hades';
import { ApiRoute, APP_ROUTES } from '@keelgate/lib/routing';
import type { Run } from '@keelgate/shared/api';
import { useRunsQuery } from '../_hooks/use-runs-query';

/** Starts the failed run's new run and opens it, or opens the one that is already at it. */
export function useRunAgain(slug: string, runId: string) {
  const router = useRouter();
  const [starting, setStarting] = useState(false);
  const [error, setError] = useState<string | null>(null);

  async function runAgain() {
    setStarting(true);
    setError(null);
    try {
      const res = await fetch(ApiRoute.runs.runAgain(runId), { method: 'POST' });
      const body = (await res.json().catch(() => ({}))) as { data?: Run; message?: string };
      if (res.ok && body.data) {
        // The button stays busy until the new page takes this one's place.
        router.push(APP_ROUTES.agents.run(slug, body.data.id));
        return;
      }
      const why = body.message ?? `The run was not started (${res.status}).`;
      setError(why.charAt(0).toUpperCase() + why.slice(1));
    } catch {
      setError('The run was not started: the server could not be reached.');
    }
    setStarting(false);
  }

  return { runAgain, starting, error };
}

export function RunAgainButton({ starting, onClick }: { starting: boolean; onClick: () => void }) {
  return (
    <Button size="sm" variant="outline" disabled={starting} onClick={onClick}>
      <Icon name="refresh-cw" size="2xs" label="" />
      {starting ? 'Starting' : 'Run again'}
    </Button>
  );
}

/** Above the thread of a run that repeats a failed one. */
export function RerunOf({ slug, runId }: { slug: string; runId: string }) {
  const runsQuery = useRunsQuery();
  return (
    <Stack direction="horizontal" align="center" gap="snug">
      <Icon name="refresh-cw" size="2xs" color="subtle" label="" />
      <Text size="supporting" color="muted">
        Runs a{' '}
        <Anchor asChild size="inherit">
          <Link href={APP_ROUTES.agents.run(slug, runId, runsQuery)}>failed run</Link>
        </Anchor>{' '}
        again, with the same first message
      </Text>
    </Stack>
  );
}
