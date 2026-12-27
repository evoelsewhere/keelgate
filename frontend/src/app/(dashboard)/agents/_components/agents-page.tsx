'use client';

/**
 * @tier 3 — agents-scoped. The /agents page: the figures for a period, then the agents as a table
 * or as cards from 1100 px and as a row list below it, then where the spend went.
 */

import { useMemo, useState } from 'react';
import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { Button, EmptyState, Icon, Skeleton, Stack } from '@keelgate/hades';
import { ManagedInGitCallout, PageHeader, PermissionHint, useIsWide } from '@keelgate/components';
import type { AgentInsightsResponse } from '@keelgate/shared/api';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { useAgentsContext } from '../_context/agents-context';
import { useHasScope, useTenantLocked } from '../../_components/permissions-provider';
import { AgentDefaultsButton } from './repository-content';
import { useAgentsInsights } from '../_hooks/use-agents-insights';
import { openBuilder } from '../_lib/builder-url';
import { DraftsButton, DraftsList, useDrafts } from './drafts-section';
import { AgentList } from './agent-list';
import { useFactoryOfAgents } from '../../factories/_hooks/use-factories';
import { AgentsFigures } from './agents-figures';
import { AgentsSpendCard } from './agents-spend-card';
import { DEFAULT_PERIOD, PERIOD_TEXT } from '../_lib/spend';
import type { Period } from '../_lib/spend';

interface AgentsPageProps {
  /** The default window's insights, fetched by the server render so first paint has data. */
  initialInsights?: AgentInsightsResponse | null;
}

export function AgentsPage({ initialInsights }: AgentsPageProps) {
  const { agentTypes, runStats, status, error, refresh } = useAgentsContext();
  const router = useRouter();
  // On a phone the header's buttons share one row, which has no room for their icons.
  const wide = useIsWide();
  const { drafts, refresh: refreshDrafts } = useDrafts();

  const [draftsOpen, setDraftsOpen] = useState(false);
  const [moves, setMoves] = useState(0);
  const factoryOf = useFactoryOfAgents(agentTypes.length > 0, moves);
  const [period, setPeriod] = useState<Period>(DEFAULT_PERIOD);

  const canCreateDelegated = useHasScope('agents:types:delegated:write');
  const canCreateAutonomous = useHasScope('agents:types:autonomous:write');
  const canCreate = canCreateDelegated || canCreateAutonomous;
  // A locked tenant takes new agents from its configuration repository, so create is not offered.
  const locked = useTenantLocked();
  const canRunAny = agentTypes.some((a) => a.canRun);

  const { insights, status: windowStatus } = useAgentsInsights(period, agentTypes, initialInsights);
  const windowData = insights?.byPeriod[period];

  const spend = useMemo(() => {
    if (!windowData) return null;
    const byAgent: Record<string, number> = {};
    let tokens = 0;
    for (const [slug, usage] of Object.entries(windowData.usage)) {
      byAgent[slug] = usage.estimated_cost_usd;
      tokens +=
        usage.cache_read_tokens +
        usage.cache_creation_tokens +
        usage.prompt_tokens +
        usage.completion_tokens;
    }
    return {
      byAgent,
      tokens,
      total: windowData.total,
      previousTotal: windowData.previousTotal,
    };
  }, [windowData]);

  // The total includes deleted agents, so what the legend rows leave over is theirs.
  const spendByAgent = agentTypes
    .map((a) => ({ name: a.name, cost: spend?.byAgent[a.slug] ?? 0 }))
    .filter((row) => row.cost > 0)
    .sort((x, y) => y.cost - x.cost);
  const remainder = (spend?.total ?? 0) - spendByAgent.reduce((n, row) => n + row.cost, 0);
  // Under half a cent is rounding in the sums, not a deleted agent.
  const deletedCost = remainder > 0.005 ? remainder : 0;

  // Without the window's outcomes the default window can fall back to the run stats.
  const outcomes =
    windowData?.outcomes ??
    (period === DEFAULT_PERIOD && runStats
      ? { completed: runStats.completed, failed: runStats.failed }
      : null);
  const live = runStats?.current;

  const loadFailed = status === 'error';
  const loading = status === 'loading';

  const newAgent = (
    <PermissionHint allowed={canCreate} action="create agents">
      <Button fullWidth={!wide} disabled={!canCreate} onClick={() => openBuilder()}>
        {wide && <Icon name="plus" size="xs" />}
        New agent
      </Button>
    </PermissionHint>
  );

  const noAgents = !loadFailed && !loading && agentTypes.length === 0;
  // With no agent to count or filter there is no figure, toolbar or spend to show.
  const failure = loadFailed ? (
    <Stack role="alert">
      <EmptyState
        bare
        icon="triangle-alert"
        title="Agents did not load"
        description={error ?? 'Something went wrong.'}
        action={
          <Button variant="outline" size="sm" onClick={() => void refresh()}>
            Try again
          </Button>
        }
      />
    </Stack>
  ) : loading ? (
    <Stack gap="none" role="status" aria-label="Loading agents" aria-busy="true">
      {Array.from({ length: 6 }, (_, i) => (
        <Stack key={i} justify="center" style={{ height: 56 }}>
          <Skeleton shape="block" width="full" size="md" />
        </Stack>
      ))}
    </Stack>
  ) : undefined;

  return (
    <Stack gap="comfortable">
      <PageHeader
        title="Agents"
        description="Who works for you, how they are doing and what they cost."
        // Where there is no agent yet, the empty state offers it, so it shows once.
        {...(!locked && !noAgents && { primaryAction: newAgent })}
        actions={
          <>
            <AgentDefaultsButton narrow={!wide} />
            {!locked && (
              <DraftsButton
                count={drafts.length}
                open={draftsOpen}
                onToggle={() => setDraftsOpen((open) => !open)}
                icon={wide}
              />
            )}
            {/* With no agent there is nothing to start, whatever the person may do. */}
            {agentTypes.length > 0 && (
              <PermissionHint allowed={canRunAny} action="start runs of any agent">
                <Button
                  variant="outline"
                  disabled={!canRunAny}
                  onClick={() => router.push(APP_ROUTES.chat)}
                >
                  {wide && <Icon name="play" size="xs" />}
                  New run
                </Button>
              </PermissionHint>
            )}
          </>
        }
      />

      {locked && <ManagedInGitCallout subject="Agents in this tenant" />}

      {/* The caller's saved builder drafts: a draft has no status, runs or spend of its own. */}
      {!locked && draftsOpen && drafts.length > 0 && (
        <DraftsList drafts={drafts} onChanged={refreshDrafts} />
      )}

      {noAgents ? (
        canCreate && !locked ? (
          <EmptyState
            icon="bot"
            title="No agents yet"
            description="An agent has its own identity, access and budget. Create one to give it work. A factory brings a whole team of them."
            action={
              <Stack direction="horizontal" gap="snug" justify="center" wrap>
                <Button onClick={() => openBuilder()}>New agent</Button>
                <Button variant="outline" asChild>
                  <Link href={APP_ROUTES.factories.list}>Factories</Link>
                </Button>
              </Stack>
            }
          />
        ) : (
          <EmptyState
            icon="bot"
            title="No agents are shared with you yet"
            description="Ask an admin for access."
          />
        )
      ) : (
        <>
          {!failure && (
            <AgentsFigures
              agents={agentTypes}
              live={live ? { count: live.live, longestMs: live.longest_live_ms } : null}
              period={period}
              onPeriodChange={setPeriod}
              loading={windowStatus === 'loading'}
              outcomes={outcomes}
              spend={spend}
            />
          )}
          <AgentList
            agents={agentTypes}
            period={period}
            live={live?.live_by_agent_type ?? null}
            spend={spend}
            factoryOf={factoryOf}
            onMoved={() => setMoves((n) => n + 1)}
            failure={failure}
          />
          {!failure && (
            <AgentsSpendCard
              agents={spendByAgent}
              deletedCost={deletedCost}
              total={spend?.total ?? 0}
              periodText={PERIOD_TEXT[period].text}
              previousText={PERIOD_TEXT[period].previous}
              models={windowData?.models}
              trend={windowData?.trend}
              previousTotal={windowData?.previousTotal}
              budgets={insights?.budgets}
              budgetsFailed={insights !== undefined && insights.budgets === undefined}
              emptyText={
                windowStatus === 'ready'
                  ? undefined
                  : windowStatus === 'loading'
                    ? 'Loading spend…'
                    : 'Spend is unavailable right now.'
              }
            />
          )}
        </>
      )}
    </Stack>
  );
}
