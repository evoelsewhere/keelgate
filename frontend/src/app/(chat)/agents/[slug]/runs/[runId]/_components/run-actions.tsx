'use client';

/** @tier 3 — run-page-scoped. What a person can start from a run that is over: it once more, or a new one. */

import Link from 'next/link';
import { Button, Icon, Stack, Text } from '@keelgate/hades';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { ENDED, type RunView } from '../_lib/run-view';
import { RunAgainButton, useRunAgain } from './run-again';

/** What the viewer may start. A delegated run is its starter's alone to run again. */
export interface MayStart {
  /** A new run with the same agent. */
  run: boolean;
  /** The failed run once more. */
  again: boolean;
}

export function RunActions({ run, may }: { run: RunView; may: MayStart }) {
  const { runAgain, starting, error } = useRunAgain(run.agent.slug, run.id);
  const again = may.again && run.state === 'failed';
  if (run.state === undefined || !ENDED.has(run.state) || (!again && !may.run)) return null;
  return (
    <Stack gap="tight" align="end">
      <Stack direction="horizontal" align="center" gap="snug" wrap>
        {again && <RunAgainButton starting={starting} onClick={() => void runAgain()} />}
        {may.run && (
          <Button size="sm" variant="outline" asChild>
            <Link href={APP_ROUTES.chatWith(run.agent.slug)}>
              <Icon name="play" size="2xs" label="" />
              New run
            </Link>
          </Button>
        )}
      </Stack>
      {error && (
        <Text size="caption" color="status-error" role="alert" style={{ maxWidth: 280 }}>
          {error}
        </Text>
      )}
    </Stack>
  );
}
