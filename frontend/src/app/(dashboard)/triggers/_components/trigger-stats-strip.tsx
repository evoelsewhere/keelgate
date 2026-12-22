'use client';

/** @tier 3 — triggers-scoped. The tenant's trigger figures, on one card above the lists. */

import { MetricStrip, type Metric } from '@keelgate/hades';
import { useIsDesktop } from '@keelgate/components';
import type { TriggerRow } from '../_types';
import { needsAttention, successRate } from '../_types/stats';
import type { StatsRange, TenantStatsRow } from '../_types/stats';

interface TriggerStatsStripProps {
  triggers: TriggerRow[];
  /** Null when the API answered without tenant stats. */
  stats: TenantStatsRow | null;
  /** All history has no window counts, so only the trigger figures show. */
  range: StatsRange;
  /** Whether the list is limited to the triggers that need attention. */
  attention: boolean;
  onToggleAttention: () => void;
}

/** Latency in the unit that reads best at the value's magnitude. */
function formatMs(ms: number | null): string {
  if (ms === null) return '—';
  return ms < 1000 ? `${ms}ms` : `${(ms / 1000).toFixed(1)}s`;
}

const count = (n: number) => n.toLocaleString('en-GB');

export function TriggerStatsStrip({
  triggers,
  stats,
  range,
  attention,
  onToggleAttention,
}: TriggerStatsStripProps) {
  const isDesktop = useIsDesktop();
  const waiting = triggers.filter(needsAttention).length;
  // A routed trigger reaches each of its candidates.
  const agents = new Set(
    triggers.flatMap((t) => (t.routing !== null ? t.routing.candidates : [t.agentTypeId])),
  ).size;

  const rate = stats === null ? null : successRate(stats);
  const attentionFigure: Metric = {
    id: 'attention',
    label: 'Needs attention',
    value: count(waiting),
    hint: waiting === 0 ? 'nothing failing' : 'failing or paused',
    ...(waiting > 0 && { tone: 'error' as const }),
    // With nothing to show the figure is not a filter, unless it is the filter to take off.
    ...((waiting > 0 || attention) && { onSelect: onToggleAttention, selected: attention }),
  };
  const successFigure: Metric = {
    id: 'success',
    label: 'Success',
    value: rate === null ? '—' : `${rate}%`,
    hint: stats === null || rate === null ? 'no deliveries yet' : `${count(stats.failed)} failed`,
  };
  const activeFigure: Metric = {
    id: 'active',
    label: 'Active',
    value: count(triggers.filter((t) => t.enabled).length),
    hint: `across ${agents} ${agents === 1 ? 'agent' : 'agents'}`,
  };

  // On a phone the list should start sooner: the kind filter counts the triggers, and the
  // Deliveries tab holds the deliveries.
  const windowed = range !== 'all';
  let metrics: Metric[];
  if (!isDesktop) {
    metrics = windowed ? [attentionFigure, successFigure] : [attentionFigure];
  } else if (!windowed) {
    metrics = [attentionFigure, activeFigure];
  } else {
    metrics = [
      attentionFigure,
      activeFigure,
      {
        id: 'deliveries',
        label: 'Deliveries',
        value: stats === null ? '—' : count(stats.deliveries),
        hint: 'authenticated',
      },
      successFigure,
      {
        id: 'dispatch',
        label: 'Dispatch',
        value: formatMs(stats?.dispatchP50Ms ?? null),
        hint:
          stats === null || stats.dispatchP95Ms === null
            ? 'no dispatches yet'
            : `p95 ${formatMs(stats.dispatchP95Ms)}`,
      },
    ];
  }

  return <MetricStrip aria-label="Trigger figures" metrics={metrics} />;
}
