'use client';

/**
 * @tier 3 — agents-scoped. The /agents page: the figures for a period, then the agents as a table
 * or as cards from 1100 px and as a row list below it, then where the spend went.
 */

import { useCallback, useMemo, useState } from 'react';
import { useRouter } from 'next/navigation';
import {
  Button,
  Card,
  CardContent,
  EmptyState,
  Grid,
  Icon,
  Input,
  SegmentedControl,
  Skeleton,
  Stack,
} from '@keelgate/hades';
import {
  ManagedInGitCallout,
  PageHeader,
  PermissionHint,
  RecordList,
  ScrollRow,
  SmartTable,
  useFitsTable,
  useIsWide,
  ViewToggle,
} from '@keelgate/components';
import type { ViewMode } from '@keelgate/components';
import type { AgentInsightsResponse } from '@keelgate/shared/api';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { useAgentsContext } from '../_context/agents-context';
import { useHasScope, useTenantLocked } from '../../_components/permissions-provider';
import { AgentDefaultsButton } from './repository-content';
import { useAgentsInsights } from '../_hooks/use-agents-insights';
import { openBuilder } from '../_lib/builder-url';
import { DraftsButton, DraftsList, useDrafts } from './drafts-section';
import { agentColumns } from './agent-columns';
import { AgentCard } from './agent-card';
import { AgentRecordCard } from './agent-record-card';
import { useRepositoryImports } from '../_hooks/use-repository-imports';
import { ImportDialog } from './imports/import-dialog';
import { RepositoriesButton, RepositoryImports } from './imports/repository-imports';
import { AgentsFigures } from './agents-figures';
import { AgentsSpendCard } from './agents-spend-card';
import { DEFAULT_PERIOD, PERIOD_TEXT } from '../_lib/spend';
import type { Period } from '../_lib/spend';
import type { AgentListRow } from '../_types';

type IdentityFilter = 'all' | 'autonomous' | 'delegated';

function matchesSearch(row: AgentListRow, query: string): boolean {
  const q = query.toLowerCase();
  return [row.name, row.slug, row.description, row.framework].some((text) =>
    text.toLowerCase().includes(q),
  );
}

interface AgentsPageProps {
  /** The default window's insights, fetched by the server render so first paint has data. */
  initialInsights?: AgentInsightsResponse | null;
}

export function AgentsPage({ initialInsights }: AgentsPageProps) {
  const { agentTypes, runStats, status, error, refresh } = useAgentsContext();
  const router = useRouter();
  const table = useFitsTable();
  // On a phone the header's buttons share one row, which has no room for their icons.
  const wide = useIsWide();
  const { drafts, refresh: refreshDrafts } = useDrafts();

  const startRun = useCallback(
    (agent: AgentListRow) => router.push(APP_ROUTES.chatWith(agent.slug)),
    [router],
  );
  const openAgent = (agent: AgentListRow) => router.push(APP_ROUTES.agents.detail(agent.slug));
  const [viewMode, setViewMode] = useState<ViewMode>('list');
  const [identity, setIdentity] = useState<IdentityFilter>('all');
  const [search, setSearch] = useState('');
  const [draftsOpen, setDraftsOpen] = useState(false);
  const { imports, refresh: refreshImports, replace: replaceImport } = useRepositoryImports();
  const [importsOpen, setImportsOpen] = useState(false);
  const [importing, setImporting] = useState(false);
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

  const columns = useMemo(
    () =>
      agentColumns({
        period,
        live: live?.live_by_agent_type ?? null,
        spend,
        onRun: startRun,
      }),
    [period, live, spend, startRun],
  );

  // One search and one filter narrow the table, the cards and the narrow list alike.
  const inIdentity =
    identity === 'all' ? agentTypes : agentTypes.filter((a) => a.identityMode === identity);
  const query = search.trim();
  const shown = [...(query ? inIdentity.filter((a) => matchesSearch(a, query)) : inIdentity)].sort(
    (a, b) => a.name.localeCompare(b.name),
  );
  const filtered = query !== '' || identity !== 'all';
  const clearFilters = () => {
    setSearch('');
    setIdentity('all');
  };

  const loadFailed = status === 'error';
  const loading = status === 'loading';
  const listMissing = loadFailed || loading;
  const identityFilter = (
    <SegmentedControl
      aria-label="Filter agents by identity mode"
      value={identity}
      onChange={(value) => setIdentity(value as IdentityFilter)}
      options={(['all', 'autonomous', 'delegated'] as const).map((value) => ({
        value,
        label: value === 'all' ? 'All' : value === 'autonomous' ? 'Autonomous' : 'Delegated',
        // With no list read there is no count to give.
        ...(!listMissing && {
          count:
            value === 'all'
              ? agentTypes.length
              : agentTypes.filter((a) => a.identityMode === value).length,
        }),
      }))}
    />
  );
  const viewToggle = <ViewToggle viewMode={viewMode} onToggle={setViewMode} />;
  const searchInput = (
    <Input
      type="search"
      value={search}
      onChange={(e) => setSearch(e.target.value)}
      placeholder="Search agents…"
      aria-label="Search agents…"
      startAdornment={<Icon name="search" size="2xs" label="" />}
    />
  );

  const newAgent = (
    <PermissionHint allowed={canCreate} action="create agents">
      <Button fullWidth={!wide} disabled={!canCreate} onClick={() => openBuilder()}>
        <Icon name="plus" size="xs" />
        New agent
      </Button>
    </PermissionHint>
  );

  const noAgents = !loadFailed && !loading && agentTypes.length === 0;
  // The empty state offers the import itself.
  const repositories =
    imports.length > 0 ? (
      <RepositoriesButton
        imports={imports}
        open={importsOpen}
        onToggle={() => setImportsOpen((open) => !open)}
      />
    ) : canCreate && !locked && !noAgents ? (
      <Button variant="ghost" onClick={() => setImporting(true)}>
        <Icon name="git-branch" size="xs" />
        Import from repository
      </Button>
    ) : null;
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

  const list =
    table && viewMode === 'list' ? (
      <SmartTable
        tableId="agents"
        data={shown}
        columns={columns}
        getRowKey={(row) => row.id}
        noun="agents"
        searchPlaceholder="Search agents…"
        searchFn={matchesSearch}
        searchQuery={search}
        onSearchChange={setSearch}
        filtered={identity !== 'all'}
        onClearFilters={clearFilters}
        defaultSortId="name"
        defaultSortDir="asc"
        quickFilters={identityFilter}
        toolbarActions={viewToggle}
        filteredEmptyMessage="No agents match"
        onRowClick={openAgent}
        rowLabel={(row) => `Open ${row.name}`}
        {...(failure && { bodyState: failure })}
      />
    ) : (
      <Stack gap="cozy">
        <Stack direction={{ base: 'vertical', md: 'horizontal' }} gap="snug" justify="between">
          <Stack direction={{ base: 'vertical', md: 'horizontal' }} gap="snug" minWidth="none">
            {searchInput}
            <ScrollRow>{identityFilter}</ScrollRow>
          </Stack>
          {table && viewToggle}
        </Stack>
        {failure ? (
          <Card>
            <CardContent padded>{failure}</CardContent>
          </Card>
        ) : !table ? (
          <RecordList
            data={shown}
            getRowKey={(row) => row.id}
            noun="agents"
            // The filter's "All" already counts them.
            showCount={false}
            filtered={filtered}
            onClearFilters={clearFilters}
            emptyMessage="No agents match"
            filteredEmptyMessage="No agents match"
            renderItem={(row) => (
              <AgentRecordCard
                agent={row}
                liveRuns={live ? (live.live_by_agent_type[row.id] ?? 0) : null}
                spend={spend ? (spend.byAgent[row.slug] ?? 0) : null}
                onOpen={openAgent}
                onRun={startRun}
              />
            )}
          />
        ) : shown.length === 0 ? (
          <EmptyState
            icon="search-x"
            title="No agents match"
            description="Try a different search or filter."
            action={
              <Button variant="outline" size="sm" onClick={clearFilters}>
                Clear filters
              </Button>
            }
          />
        ) : (
          <Grid cols={{ base: 1, sm: 2, lg: 3 }} gap="comfortable">
            {shown.map((agent) => (
              <AgentCard
                key={agent.id}
                agent={agent}
                liveRuns={live ? (live.live_by_agent_type[agent.id] ?? 0) : null}
                spend={spend ? (spend.byAgent[agent.slug] ?? 0) : null}
                onRun={startRun}
              />
            ))}
          </Grid>
        )}
      </Stack>
    );

  return (
    <Stack gap="comfortable">
      <PageHeader
        title="Agents"
        description="Who works for you, how they are doing and what they cost."
        // Where there is no agent yet, the empty state offers it, so it shows once.
        {...(!locked && !noAgents && { primaryAction: newAgent })}
        actions={
          <>
            <AgentDefaultsButton />
            {!locked && (
              <DraftsButton
                count={drafts.length}
                open={draftsOpen}
                onToggle={() => setDraftsOpen((open) => !open)}
                icon={wide}
              />
            )}
            {wide && repositories}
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

      {/* The header's row has no room for it on a phone. */}
      {!wide && repositories && <Stack direction="horizontal">{repositories}</Stack>}

      {locked && <ManagedInGitCallout subject="Agents in this tenant" />}

      {/* The caller's saved builder drafts: a draft has no status, runs or spend of its own. */}
      {!locked && draftsOpen && drafts.length > 0 && (
        <DraftsList drafts={drafts} onChanged={refreshDrafts} />
      )}

      {importsOpen && imports.length > 0 && (
        <RepositoryImports
          imports={imports}
          canWrite={canCreate && !locked}
          onAdd={() => setImporting(true)}
          onChange={replaceImport}
          onRefresh={() => {
            refreshImports();
            void refresh();
          }}
        />
      )}
      {importing && (
        <ImportDialog
          onClose={() => setImporting(false)}
          onImported={(imported) => {
            replaceImport(imported);
            setImportsOpen(true);
            void refresh();
          }}
          onUnanswered={() => {
            refreshImports();
            void refresh();
          }}
        />
      )}

      {noAgents ? (
        canCreate && !locked ? (
          <EmptyState
            icon="bot"
            title="No agents yet"
            description="An agent has its own identity, access and budget. Create one to give it work."
            action={
              <Stack direction="horizontal" gap="snug" justify="center" wrap>
                <Button onClick={() => openBuilder()}>New agent</Button>
                <Button variant="outline" onClick={() => setImporting(true)}>
                  Import from repository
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
          {list}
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
