'use client';

/** @tier 3: factories-scoped. The agents of a factory: the list of the Agents page, for these alone. */

import { useEffect, useMemo, useState, type ReactNode } from 'react';
import { EmptyState, SegmentedControl, Stack, Text } from '@keelgate/hades';
import type { AgentRunStats, Factory } from '@keelgate/shared/api';
import { AgentList } from '../../../agents/_components/agent-list';
import { useAgentsInsights } from '../../../agents/_hooks/use-agents-insights';
import { DEFAULT_PERIOD, PERIOD_OPTIONS, PERIOD_TEXT, isPeriod } from '../../../agents/_lib/spend';
import type { Period } from '../../../agents/_lib/spend';
import { fetchRunStats } from '../../../agents/_services/agents-api';
import { toAgentListRow, toAgentTypeRow } from '../../../agents/_types';
import type { FactoryParts } from '../../_lib/flow-model';
import { memberIds } from '../../_lib/factory-words';

/** How often the count of running runs is read again. */
const LIVE_MS = 20_000;

/** The runs live now by agent, null until they are read or when they cannot be. */
function useLiveRuns(): Record<string, number> | null {
  const [stats, setStats] = useState<AgentRunStats | null>(null);
  useEffect(() => {
    let open = true;
    const load = () =>
      void fetchRunStats(DEFAULT_PERIOD).then(({ data }) => {
        if (open && data) setStats(data);
      });
    load();
    const timer = window.setInterval(() => {
      if (document.visibilityState === 'visible') load();
    }, LIVE_MS);
    return () => {
      open = false;
      window.clearInterval(timer);
    };
  }, []);
  return stats?.current?.live_by_agent_type ?? null;
}

export interface AgentsTabProps {
  factory: Factory;
  parts: FactoryParts;
  /** Opens the builder for an agent of this factory. Left out where none can be made here. */
  newAgent?: ReactNode;
  onMoved: () => void;
}

export function AgentsTab({ factory, parts, newAgent, onMoved }: AgentsTabProps) {
  const [period, setPeriod] = useState<Period>(DEFAULT_PERIOD);
  const rows = useMemo(() => {
    const ids = memberIds(factory.agents);
    return (parts.agents ?? [])
      .filter((a) => ids.has(a.id))
      .map((a) => toAgentListRow(toAgentTypeRow(a)));
  }, [factory, parts.agents]);
  const hidden = memberIds(factory.agents).size - rows.length;
  const live = useLiveRuns();
  const { insights, status } = useAgentsInsights(period, rows);
  const usage = insights?.byPeriod[period]?.usage;
  const spend = useMemo(() => {
    if (!usage) return null;
    const byAgent = Object.fromEntries(
      rows.map((r) => [r.slug, usage[r.slug]?.estimated_cost_usd ?? 0]),
    );
    return { byAgent, total: Object.values(byAgent).reduce((n, cost) => n + cost, 0) };
  }, [usage, rows]);

  if (parts.agents === null) {
    return (
      <Stack role="alert">
        <EmptyState
          icon="triangle-alert"
          title="Agents did not load"
          description="Load the page again to try once more."
        />
      </Stack>
    );
  }
  if (rows.length === 0) {
    return (
      <EmptyState
        icon="bot"
        title={hidden > 0 ? 'None of its agents is shared with you' : 'No agents yet'}
        description={
          hidden > 0
            ? 'Ask an admin for access.'
            : factory.import
              ? 'The repository has brought none that was applied.'
              : 'Make one here, or move one here from the list of all agents.'
        }
        action={hidden > 0 ? undefined : newAgent}
      />
    );
  }
  return (
    <Stack gap="comfortable">
      <Stack direction="horizontal" align="center" justify="between" gap="snug" wrap>
        <Text size="supporting" weight="emphasis">
          {status === 'failed'
            ? 'Spend is unavailable right now'
            : `Spend in the ${PERIOD_TEXT[period].text}`}
        </Text>
        <Stack direction="horizontal" align="center" gap="snug" wrap>
          <SegmentedControl
            aria-label="Period"
            value={period}
            onChange={(value) => isPeriod(value) && setPeriod(value)}
            options={PERIOD_OPTIONS}
          />
          {newAgent}
        </Stack>
      </Stack>
      <AgentList agents={rows} period={period} live={live} spend={spend} onMoved={onMoved} />
      {hidden > 0 && (
        <Text size="caption" color="subtle">
          {hidden === 1 ? 'One more agent is' : `${hidden} more agents are`} not shared with you.
        </Text>
      )}
    </Stack>
  );
}
