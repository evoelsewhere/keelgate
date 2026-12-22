'use client';

/**
 * @tier 3 — agents-scoped. The period control and the figures above the agent list: how many
 * agents, what runs now, and what finished and was spent in the period.
 */

import Link from 'next/link';
import { Anchor, MetricStrip, SegmentedControl, Stack, Text } from '@keelgate/hades';
import type { Metric } from '@keelgate/hades';
import { useFitsTable } from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { fmtTokens, fmtUsd } from '@keelgate/utils';
import { PERIOD_OPTIONS, PERIOD_TEXT, spendChange } from '../_lib/spend';
import type { Period } from '../_lib/spend';
import { formatDuration } from '../_types';
import type { AgentListRow } from '../_types';

/** The Runs page with the running filter picked: the runs the "Running now" figure counts. */
const RUNNING_RUNS = `${APP_ROUTES.runs}?quick=active`;

export interface AgentsFiguresProps {
  agents: AgentListRow[];
  /** Runs live now and how long the oldest has run; null when they could not be read. */
  live: { count: number; longestMs: number } | null;
  period: Period;
  onPeriodChange: (period: Period) => void;
  /** Whether the period's figures are on their way, which a missing figure then says. */
  loading: boolean;
  /** Runs that finished in the period; null when they could not be read. */
  outcomes: { completed: number; failed: number } | null;
  /** Spend and tokens in the period; null when they could not be read. */
  spend: { total: number; previousTotal?: number | undefined; tokens: number } | null;
}

function agentsHint(agents: AgentListRow[]): string {
  const inState = (state: AgentListRow['state']) => agents.filter((a) => a.state === state).length;
  return [
    `${inState('active')} healthy`,
    inState('provisioning') > 0 ? `${inState('provisioning')} starting` : '',
    inState('deleting') > 0 ? `${inState('deleting')} deleting` : '',
  ]
    .filter(Boolean)
    .join(', ');
}

/** "up 18%, 30.0M tokens", with the change on the period before first. */
function spendHint(spend: NonNullable<AgentsFiguresProps['spend']>): string {
  const change = spendChange(spend.total, spend.previousTotal);
  const moved =
    change === null
      ? ''
      : change === 0
        ? 'no change'
        : `${change > 0 ? 'up' : 'down'} ${Math.abs(change)}%`;
  const tokens = spend.tokens > 0 ? `${fmtTokens(spend.tokens)} tokens` : '';
  return [moved, tokens].filter(Boolean).join(', ') || 'no usage yet';
}

export function AgentsFigures({
  agents,
  live,
  period,
  onPeriodChange,
  loading,
  outcomes,
  spend,
}: AgentsFiguresProps) {
  const roomy = useFitsTable();
  const missing = loading ? 'loading' : 'unavailable';
  const periodText = PERIOD_TEXT[period].text;
  const finished = outcomes ? outcomes.completed + outcomes.failed : 0;

  const running: Metric = {
    id: 'running',
    label: 'Running now',
    value: live ? live.count : '–',
    hint: !live ? (
      'unavailable'
    ) : live.count === 0 ? (
      'nothing running'
    ) : (
      <>
        {/* Narrower than 1100 px, a cell has room for the link alone. */}
        {roomy && `longest ${formatDuration(live.longestMs).split(' ')[0]}, `}
        <Anchor asChild>
          <Link href={RUNNING_RUNS}>Open runs</Link>
        </Anchor>
      </>
    ),
  };

  return (
    <Stack gap="snug">
      <Stack direction="horizontal" align="center" justify="between" gap="snug" wrap>
        <Text size="supporting" weight="emphasis">
          {`${periodText.charAt(0).toUpperCase()}${periodText.slice(1)}`}
        </Text>
        <SegmentedControl
          aria-label="Period"
          value={period}
          onChange={(value) => onPeriodChange(value as Period)}
          options={PERIOD_OPTIONS}
        />
      </Stack>
      <MetricStrip
        aria-label="Agent figures"
        metrics={[
          { id: 'agents', label: 'Agents', value: agents.length, hint: agentsHint(agents) },
          running,
          {
            id: 'finished',
            label: 'Finished runs',
            value: outcomes ? finished : '–',
            hint: !outcomes
              ? missing
              : finished > 0
                ? `${Math.round((outcomes.completed / finished) * 100)}% completed`
                : 'no runs yet',
          },
          {
            id: 'spend',
            label: 'Spend',
            value: spend ? fmtUsd(spend.total) : '–',
            hint: spend ? spendHint(spend) : missing,
          },
        ]}
      />
    </Stack>
  );
}
