'use client';

/**
 * @tier 3 · agents/[slug]-scoped. The Overview tab: the period and its figures, then the newest
 * runs, what the agent may access, its spend, its run durations, its instructions and the rest
 * about it. From 1280 px the runs and instructions have a column of their own beside the others.
 */

import { SidebarLayout, Stack } from '@keelgate/hades';
import { useMinWidth } from '@keelgate/components';
import { managedInGit } from '@keelgate/lib/declarative';
import type { Period } from '../../_lib/spend';
import type { AgentOverview } from '../../_lib/overview';
import type { WindowStatus } from '../../_hooks/use-period-cache';
import { PeriodRow } from '../../_components/period-row';
import { useTenantLocked } from '../../../_components/permissions-provider';
import { useAgentDetailContext } from '../_context/agent-detail-context';
import { AgentFigures } from './agent-figures';
import { AgentInstructionsCard } from './agent-instructions-card';
import { AccessCard } from './agent-access-card';
import { AboutCard, DurationCard, RecentRunsCard } from './agent-overview-cards';
import { AgentSpendCard } from './agent-spend-card';

/** The width from which the Overview has two columns. */
const TWO_COLUMNS = 1280;

interface AgentOverviewTabProps {
  /** Absent until a period has loaded, or when the caller may read neither part. */
  overview: AgentOverview | undefined;
  /** The selected period's load state; the figures on screen dim while it loads. */
  status: WindowStatus;
  period: Period;
  onPeriodChange: (period: Period) => void;
  /** Changes become pull requests, since a repository holds the agent. */
  canPropose?: boolean;
  /** Opens the Configure modal at the Behaviour step. */
  onEditInstructions: () => void;
  /** Opens the Configure modal at the Tools step. */
  onAddAccess: () => void;
  /** Switches the page to the Runs tab. */
  onViewAllRuns: () => void;
  onStartRun: () => void;
}

export function AgentOverviewTab({
  overview,
  status,
  period,
  onPeriodChange,
  canPropose = false,
  onEditInstructions,
  onAddAccess,
  onViewAllRuns,
  onStartRun,
}: AgentOverviewTabProps) {
  const { agent } = useAgentDetailContext();
  const locked = useTenantLocked();
  const twoColumns = useMinWidth(TWO_COLUMNS);
  if (!agent) return null;

  const usage = overview?.usage;
  const runs = overview?.runs;
  const loading = status === 'loading';
  // Edit stays visible but disabled where the Configure form would be read only.
  const canEdit = canPropose || (agent.canEdit && !managedInGit(agent.declared, locked));

  const recent = <RecentRunsCard onViewAll={onViewAllRuns} onStartRun={onStartRun} />;
  const instructions = (
    <AgentInstructionsCard
      prompt={agent.systemPrompt}
      onEdit={onEditInstructions}
      editDisabled={!canEdit}
    />
  );
  const access = <AccessCard agent={agent} {...(canEdit && { onAdd: onAddAccess })} />;
  const spend = usage && (
    <AgentSpendCard
      models={usage.models}
      trend={usage.trend}
      total={usage.spend}
      budget={overview.budget}
    />
  );
  const duration = runs && runs.finished > 0 && (
    <DurationCard durations={runs.durations} finished={runs.finished} />
  );
  const about = <AboutCard agent={agent} />;

  return (
    <Stack gap="comfortable">
      <PeriodRow period={period} onChange={onPeriodChange} />
      <Stack
        gap="loose"
        aria-busy={loading}
        style={{ opacity: loading && overview ? 0.6 : 1, transition: 'opacity 150ms' }}
      >
        <AgentFigures overview={overview} status={status} />
        {twoColumns ? (
          <SidebarLayout sidebarWidth="22rem" gap="loose">
            <SidebarLayout.Main>
              <Stack gap="loose" style={{ minWidth: 0 }}>
                {recent}
                {instructions}
              </Stack>
            </SidebarLayout.Main>
            <SidebarLayout.Sidebar>
              <Stack gap="loose" style={{ minWidth: 0 }}>
                {access}
                {spend}
                {duration}
                {about}
              </Stack>
            </SidebarLayout.Sidebar>
          </SidebarLayout>
        ) : (
          <Stack gap="loose" minWidth="none">
            {recent}
            {access}
            {spend}
            {duration}
            {instructions}
            {about}
          </Stack>
        )}
      </Stack>
    </Stack>
  );
}
