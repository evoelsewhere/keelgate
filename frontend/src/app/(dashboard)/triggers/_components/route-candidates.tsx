'use client';

/** @tier 3 — triggers-scoped. A router's answer for each candidate and what came of it. */

import { Badge, Progress, Stack, StatusDot, Text } from '@keelgate/hades';
import type { RoutePickRow } from '../_types';
import { breakable } from './routing-words';

const STATUS: Record<NonNullable<RoutePickRow['status']>, string> = {
  started: 'Started',
  joined: 'Joined',
  failed: 'Failed',
};

/** What happened to a candidate, or would have, in a word. */
function outcomeOf(pick: RoutePickRow, preview: boolean): string {
  if (pick.status !== null) return STATUS[pick.status];
  if (!pick.chosen) return 'Not chosen';
  return preview ? 'Would start' : 'Chosen';
}

export function RouteCandidates({
  picks,
  nameOf,
  preview,
  showRuns = false,
}: {
  picks: RoutePickRow[];
  nameOf: (agentTypeId: string) => string;
  /** Nothing was started: the list says what would happen. */
  preview: boolean;
  /** Names each candidate's run, where one delivery reached several. */
  showRuns?: boolean;
}) {
  return (
    <Stack gap="cozy">
      {picks.map((pick) => {
        const name = nameOf(pick.agentTypeId);
        const marked = pick.chosen || pick.status !== null;
        return (
          <Stack key={pick.agentTypeId} gap="tight" minWidth="none">
            <Stack direction="horizontal" align="center" gap="snug" wrap>
              <StatusDot
                status={pick.status === 'failed' ? 'error' : marked ? 'healthy' : 'muted'}
                size="sm"
                aria-hidden
              />
              <Text size="caption" weight={marked ? 'emphasis' : undefined} truncate>
                {name}
              </Text>
              <Text size="micro" color="subtle">
                {outcomeOf(pick, preview)}
              </Text>
              <Stack grow align="end">
                {pick.probability !== null ? (
                  <Text mono tabular size="caption" color={marked ? undefined : 'muted'}>
                    {pick.probability.toFixed(2)}
                  </Text>
                ) : (
                  pick.level !== null && (
                    <Badge variant="secondary" size="sm">
                      {pick.level} confidence
                    </Badge>
                  )
                )}
              </Stack>
            </Stack>
            {pick.probability !== null && (
              <Progress
                size="sm"
                value={pick.probability * 100}
                label={`${name} score`}
                variant={pick.chosen ? 'default' : 'pending'}
              />
            )}
            {showRuns && pick.runId !== null && (
              <Text size="micro" mono color="accent">
                {pick.runId}
              </Text>
            )}
            {pick.reason !== null && pick.reason !== '' && (
              <Text size="caption" color="muted">
                {breakable(pick.reason)}
              </Text>
            )}
            {pick.error !== null && (
              <Text size="micro" mono color="subtle" preserveWhitespace>
                {breakable(pick.error)}
              </Text>
            )}
          </Stack>
        );
      })}
    </Stack>
  );
}
