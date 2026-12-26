'use client';

/**
 * @tier 3 — run-page-scoped. The line an ended run closes with in place of the composer: how it
 * ended, the failed run once more, a new run with the same agent, and for a spent budget whose it was, when it resets and a
 * way to raise it.
 */

import type { ReactNode } from 'react';
import Link from 'next/link';
import { Button, Icon, Stack, Text } from '@keelgate/hades';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { useRunLayout } from '../_lib/run-layout';
import type { RunView } from '../_lib/run-view';
import { EDGE } from '../_lib/run-styles';
import { RunAgainButton, useRunAgain } from './run-again';
import { stateLabel } from './run-header';

export function EndLine({
  run,
  canRaiseBudget,
  canRun,
  canRunAgain,
  saveCase,
}: {
  run: RunView;
  canRaiseBudget: boolean;
  /** Offers a new run with the same agent. */
  canRun: boolean;
  /** Offers to run a failed run again. A delegated run is its starter's alone. */
  canRunAgain: boolean;
  /** Saves the run's work as a case of its agent, where the viewer may. */
  saveCase?: ReactNode;
}) {
  const { runAgain, starting, error } = useRunAgain(run.agent.slug, run.id);
  const newRun = canRun && (
    <Button size="sm" variant="outline" asChild>
      <Link href={APP_ROUTES.chatWith(run.agent.slug)}>
        <Icon name="play" size="2xs" label="" />
        New run
      </Link>
    </Button>
  );
  const phone = useRunLayout() === 'phone';
  const b = run.budgetStop;
  const pad = phone ? '12px 16px 16px' : '14px 32px 20px';
  if (run.state === 'budget_exhausted') {
    return (
      <Stack
        direction="horizontal"
        align="center"
        gap="cozy"
        wrap
        style={{ padding: pad, boxShadow: EDGE.top }}
      >
        {/* One piece, so the buttons wrap under it instead of squeezing it to a word a line. */}
        <Stack direction="horizontal" align="center" gap="cozy" style={{ flex: '1 1 16rem' }}>
          <Icon name="circle-alert" size="2xs" color="status-error" label="" />
          <Stack grow minWidth="none" gap="tight">
            <Text size="supporting" weight="emphasis">
              {b
                ? `Stopped: ${b.whose} of $${b.limitUsd.toFixed(2)} is spent`
                : 'Stopped: the budget is spent'}
            </Text>
            <Text size="caption" color="subtle">
              Model calls were refused.
              {b?.resets ? ` The budget resets ${b.resets}.` : ''}
            </Text>
          </Stack>
        </Stack>
        {canRaiseBudget && (
          <Button size="sm" variant="outline" asChild>
            <Link href={APP_ROUTES.modelGateway.budgets}>Raise budget</Link>
          </Button>
        )}
        {saveCase}
        {newRun}
      </Stack>
    );
  }
  const status = stateLabel(run);
  if (!status) return null;
  return (
    <Stack
      direction="horizontal"
      align="center"
      gap="snug"
      wrap
      style={{ padding: pad, boxShadow: EDGE.top }}
    >
      <Icon
        name={status.icon}
        size="2xs"
        color={status.tone === 'muted' ? 'subtle' : status.tone}
        label=""
      />
      <Text size="supporting" weight="emphasis">
        {status.label}
      </Text>
      <Stack grow />
      {canRunAgain && run.state === 'failed' && (
        <RunAgainButton starting={starting} onClick={() => void runAgain()} />
      )}
      {saveCase}
      {newRun}
      {error && (
        <Text size="supporting" color="status-error" role="alert" style={{ flexBasis: '100%' }}>
          {error}
        </Text>
      )}
    </Stack>
  );
}
