'use client';

/** @tier 3 — agents-scoped. The runs in flight right now, with the mix of states in the header. */

import Link from 'next/link';
import { Card, CardContent, CardFooter, CardHeader, Stack, Text } from '@keelgate/hades';
import { useIsWide } from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { RUNNING_ROWS } from '../_lib/spend';
import { formatDuration } from '../_types';
import type { RunRow } from '../_types';
import { RunListRow } from './run-row';

export interface RunningNowCardProps {
  /** The newest live runs, at most RUNNING_ROWS of them. */
  runs: RunRow[];
  /** Every live run, counted by the server; null when the counts could not be read. */
  counts: {
    running: number;
    starting: number;
    queued: number;
    total: number;
    longestMs: number;
  } | null;
  /** Why the runs could not be read; shown instead of the empty message. */
  error?: string | null;
}

export function RunningNowCard({ runs, counts, error = null }: RunningNowCardProps) {
  const total = counts?.total ?? runs.length;
  const wide = useIsWide();
  const mix = counts
    ? `${counts.running} running · ${counts.starting} starting · ${counts.queued} queued`
    : null;

  return (
    <Stack asChild gap="none" overflow="hidden">
      <Card column divide>
        <CardHeader
          leadingIcon="activity"
          title="Running now"
          description={
            total > 0 ? `${total} ${total === 1 ? 'run' : 'runs'} in progress` : undefined
          }
          action={
            // A phone has no room beside the title for the mix of states, so it moves under it.
            counts && total > 0 && wide ? (
              <Stack gap="tight" align="end" textAlign="end">
                <Text size="caption" color="muted">
                  {mix}
                </Text>
                <Text size="caption" color="subtle">
                  Longest {formatDuration(counts.longestMs)}
                </Text>
              </Stack>
            ) : undefined
          }
          divider
        />
        {counts && total > 0 && !wide && (
          <Stack padding="comfortable" gap="tight">
            <Text size="caption" color="muted">
              {mix}
            </Text>
            <Text size="caption" color="subtle">
              Longest {formatDuration(counts.longestMs)}
            </Text>
          </Stack>
        )}
        {runs.length === 0 ? (
          <CardContent padded grow>
            <Text size="supporting" color="muted">
              {error ?? 'Nothing is running. Start a run to see it here.'}
            </Text>
          </CardContent>
        ) : (
          // No header row: each row explains itself, and the whole row is the link to the run.
          // Rows are stacked rather than a table's cells, so a long title ends in an ellipsis at
          // the card's edge instead of stretching the table past it.
          runs.slice(0, RUNNING_ROWS).map((run) => (
            <Stack key={run.id} asChild padding="comfortable" minWidth="none">
              <Link
                href={APP_ROUTES.agents.run(run.agentTypeSlug, run.id)}
                aria-label={`Open run ${run.id.slice(0, 8)}`}
              >
                <RunListRow row={run} showAgent time="elapsed" maxChips={1} />
              </Link>
            </Stack>
          ))
        )}
        {total > runs.length && (
          <CardFooter compact>
            <Text size="caption" color="subtle">
              +{total - runs.length} more {total - runs.length === 1 ? 'run' : 'runs'} not shown
            </Text>
          </CardFooter>
        )}
      </Card>
    </Stack>
  );
}
