'use client';

/**
 * @tier 3 — run-page-scoped. What happened to a run that has no answer to show: it failed, its budget was
 * spent, someone stopped it, or it is still at work. It says why and what a person can do.
 */

import type { ReactNode } from 'react';
import Link from 'next/link';
import { Button, Callout, Stack, Text } from '@keelgate/hades';
import { LocalTime } from '@keelgate/components/local-time';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { plural } from '@keelgate/utils';
import { lastError } from '../_lib/run-activity';
import type { RunView } from '../_lib/run-view';
import type { MayStart } from './run-actions';

function Said({
  tone,
  title,
  children,
  action,
}: {
  tone: 'info' | 'warning' | 'error';
  title: string;
  children?: ReactNode;
  action?: ReactNode;
}) {
  return (
    <Callout variant={tone}>
      <Stack gap="snug" align="start">
        <Stack gap="tight">
          <Text size="supporting" weight="strong">
            {title}
          </Text>
          {children}
        </Stack>
        {action}
      </Stack>
    </Callout>
  );
}

const Line = ({ children }: { children: ReactNode }) => (
  <Text size="supporting" color="muted" style={{ overflowWrap: 'anywhere' }}>
    {children}
  </Text>
);

/** Stands where the messages and events of the run were. */
export function RecordDeleted({ record }: { record: NonNullable<RunView['recordDeleted']> }) {
  return (
    <Said tone="info" title="The messages and events of this run were deleted">
      <Line>
        Deleted on <LocalTime at={record.at} />, when this install kept them for{' '}
        {plural(record.keptDays, 'day', 'days')} after the end of a run. The summary, the cost and
        the grades of the run stay.
      </Line>
    </Said>
  );
}

/** What a person who may start a run can do about one that was cut short. */
function nextStep(may: MayStart, failed: boolean): string {
  if (failed && may.again) return 'Run it again to give the same first message to a new run.';
  return may.run ? 'Start a new run to go on with the work.' : '';
}

/** Nothing for a run whose answer says it all. `answered` is whether the agent gave one. */
export function RunOutcome({
  run,
  answered,
  canRaiseBudget,
  may,
}: {
  run: RunView;
  answered: boolean;
  canRaiseBudget: boolean;
  may: MayStart;
}) {
  switch (run.state) {
    case 'failed': {
      const error = lastError(run.entries);
      const next = nextStep(may, true);
      return (
        <Said tone="error" title="This run failed">
          <Line>{error?.text ?? 'No reason was recorded.'}</Line>
          {error?.detail && (
            <Text size="caption" color="subtle" mono style={{ overflowWrap: 'anywhere' }}>
              {error.detail}
            </Text>
          )}
          {next && <Line>{next}</Line>}
        </Said>
      );
    }
    case 'budget_exhausted': {
      const b = run.budgetStop;
      return (
        <Said
          tone="error"
          title={
            b
              ? `Stopped: ${b.whose} of $${b.limitUsd.toFixed(2)} is spent`
              : 'Stopped: the budget is spent'
          }
          action={
            canRaiseBudget && (
              <Button size="sm" variant="outline" asChild>
                <Link href={APP_ROUTES.modelGateway.budgets}>Raise budget</Link>
              </Button>
            )
          }
        >
          <Line>
            Model calls were refused.
            {b?.resets ? ` The budget resets ${b.resets}.` : ''}
            {canRaiseBudget ? '' : ' Someone who may change budgets can raise it.'}
          </Line>
        </Said>
      );
    }
    case 'terminated': {
      const did = run.recordDeleted ? '' : 'What it did until then is in Activity.';
      const says = [did, nextStep(may, false)].filter(Boolean).join(' ');
      return (
        <Said tone="warning" title="This run was stopped before it was done">
          {says && <Line>{says}</Line>}
        </Said>
      );
    }
    case 'completed':
      // What it said last is not known any more.
      return answered || run.recordDeleted ? null : (
        <Said tone="info" title="The agent ended without a last message">
          <Line>What it did is in Activity.</Line>
        </Said>
      );
    case 'idle':
      // The words of an agent that waits are its answer, and the composer says that it waits.
      return answered ? null : (
        <Said tone="info" title={`${run.agent.name} waits without a last message`}>
          <Line>What it did is in Activity.</Line>
        </Said>
      );
    case 'pending':
      return (
        <Said tone="info" title="This run is in the queue">
          <Line>Its result shows here once it has worked.</Line>
        </Said>
      );
    default:
      return (
        <Said tone="info" title={`${run.agent.name} is at work`}>
          <Line>Its result shows here once it is done. Activity shows what it does now.</Line>
        </Said>
      );
  }
}
