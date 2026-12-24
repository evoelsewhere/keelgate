'use client';

/** @tier 3 — run-page-scoped. The agents that went on with the run's work, under its last words. */

import Link from 'next/link';
import { Anchor, Card, Stack, Text } from '@keelgate/hades';
import { AgentAvatar, RUN_AVATAR_STATE } from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { useRunsQuery } from '../_hooks/use-runs-query';
import type { ChainRun } from '../_lib/chain-runs';
import { RunMark } from './run-mark';

/** One line for each run, in the order they started. Nothing when nobody went on. */
export function HandedOn({ runs }: { runs: ChainRun[] }) {
  const runsQuery = useRunsQuery();
  if (runs.length === 0) return null;
  return (
    <Card>
      <Stack gap="snug" padding="comfortable" role="region" aria-label="Handed on to">
        <Text size="caption" color="subtle">
          Handed on to
        </Text>
        {runs.map((r) => (
          <Stack key={r.id} direction="horizontal" align="center" gap="snug" minWidth="none">
            <AgentAvatar
              slug={r.slug}
              size={20}
              state={RUN_AVATAR_STATE[r.running ? 'active' : 'completed']}
            />
            <Text size="supporting" truncate style={{ flex: 1, minWidth: 0 }}>
              <Anchor asChild size="inherit">
                <Link
                  href={APP_ROUTES.agents.run(r.slug, r.id, runsQuery)}
                  aria-label={`${r.label}, started ${r.meta}`}
                >
                  {r.label}
                </Link>
              </Anchor>
            </Text>
            <RunMark running={r.running} failed={r.failed} />
            <Text size="caption" color="subtle" tabular>
              {r.meta}
            </Text>
          </Stack>
        ))}
      </Stack>
    </Card>
  );
}
