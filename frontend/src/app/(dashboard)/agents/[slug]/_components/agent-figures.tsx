'use client';

/**
 * @tier 3 · agents/[slug]-scoped. The Overview's figures for a period: runs, success, median time,
 * tokens and spend. Figures the person may not read are left out; ones that did not load say so.
 */

import { MetricStrip } from '@keelgate/hades';
import type { Metric } from '@keelgate/hades';
import { fmtTokens, fmtUsd } from '@keelgate/utils';
import type { AgentOverview } from '../../_lib/overview';
import { formatDuration } from '../../_types';

const NOT_LOADED = 'Did not load';

/** "11m 2s", and "3m" rather than "3m 0s". */
const duration = (ms: number) => formatDuration(ms).replace(/ 0[ms]$/, '');

function runFigures(overview: AgentOverview | undefined, failed: boolean): Metric[] {
  const runs = overview?.runs;
  if (!runs)
    return failed
      ? [
          { id: 'runs', label: 'Runs', value: '–', hint: NOT_LOADED },
          { id: 'success', label: 'Success', value: '–', hint: NOT_LOADED },
          { id: 'median', label: 'Median time', value: '–', hint: NOT_LOADED },
        ]
      : [];
  const { durations } = runs;
  return [
    {
      id: 'runs',
      label: 'Runs',
      value: runs.total,
      hint: runs.total > 0 ? `${runs.triggered} triggered, ${runs.manual} manual` : 'no runs yet',
    },
    {
      id: 'success',
      label: 'Success',
      value: runs.successRate === null ? '–' : `${runs.successRate}%`,
      hint: runs.finished > 0 ? `${runs.completed} done, ${runs.failed} failed` : 'none finished',
    },
    {
      id: 'median',
      label: 'Median time',
      value: runs.finished > 0 ? duration(durations.median_ms) : '–',
      hint:
        runs.finished === 0
          ? 'none finished'
          : durations.capped
            ? `p95 ${duration(durations.p95_ms)}`
            : `longest ${duration(durations.longest_ms)}`,
    },
  ];
}

function usageFigures(overview: AgentOverview | undefined, failed: boolean): Metric[] {
  const usage = overview?.usage;
  if (!usage)
    return failed
      ? [
          { id: 'tokens', label: 'Tokens', value: '–', hint: NOT_LOADED },
          { id: 'spend', label: 'Spend', value: '–', hint: NOT_LOADED },
        ]
      : [];
  return [
    {
      id: 'tokens',
      label: 'Tokens',
      value: fmtTokens(usage.tokens.total),
      hint: usage.cachedShare === null ? 'no usage yet' : `${usage.cachedShare}% cached`,
    },
    {
      id: 'spend',
      label: 'Spend',
      value: fmtUsd(usage.spend),
      hint:
        usage.change === null
          ? 'nothing before to compare'
          : usage.change === 0
            ? 'no change'
            : `${usage.change > 0 ? 'up' : 'down'} ${Math.abs(usage.change)}%`,
    },
  ];
}

/** The figures' labels, for the strip that stands in while the first period loads. */
const LOADING: Metric[] = ['Runs', 'Success', 'Median time', 'Tokens', 'Spend'].map((label) => ({
  id: label,
  label,
  value: null,
  hint: ' ',
}));

export function AgentFigures({
  overview,
  status,
}: {
  overview: AgentOverview | undefined;
  status: 'loading' | 'ready' | 'failed';
}) {
  if (!overview && status === 'loading')
    return <MetricStrip aria-label="Run and usage figures" loading metrics={LOADING} />;
  // Without figures the period's status says whether the load failed; with them each part does.
  const runsFailed = overview ? overview.failed.runs : status === 'failed';
  const usageFailed = overview ? overview.failed.usage : status === 'failed';
  const metrics = [...runFigures(overview, runsFailed), ...usageFigures(overview, usageFailed)];
  if (metrics.length === 0) return null;
  return <MetricStrip aria-label="Run and usage figures" metrics={metrics} />;
}
