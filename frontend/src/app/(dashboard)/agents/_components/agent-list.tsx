'use client';

/**
 * @tier 3: agents-scoped. Agents as a table or as cards from 1100 px and as a row list below it, with one search and one
 * filter over all three. The page of all agents and the page of a factory both show it.
 */

import { useCallback, useMemo, useState, type ReactNode } from 'react';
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
  Stack,
} from '@keelgate/hades';
import { RecordList, ScrollRow, SmartTable, useFitsTable, ViewToggle } from '@keelgate/components';
import type { ViewMode } from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import type { FactoryRef } from '../../factories/_hooks/use-factories';
import type { Period } from '../_lib/spend';
import type { AgentListRow } from '../_types';
import { useTenantLocked } from '../../_components/permissions-provider';
import { MoveAgentDialog } from './move-agent-dialog';
import { AgentCard } from './agent-card';
import { agentColumns, type AgentColumnData } from './agent-columns';
import { AgentRecordCard } from './agent-record-card';

type IdentityFilter = 'all' | 'autonomous' | 'delegated';

function matchesSearch(row: AgentListRow, query: string): boolean {
  const q = query.toLowerCase();
  return [row.name, row.slug, row.description, row.framework].some((text) =>
    text.toLowerCase().includes(q),
  );
}

export interface AgentListProps {
  agents: AgentListRow[];
  /** What the spend covers. */
  period: Period;
  /** Runs live now by agent id, or null when the counts could not be read. */
  live: AgentColumnData['live'];
  /** Spend in the period by agent slug, or null when it could not be read. */
  spend: AgentColumnData['spend'];
  /** The factories the agents came from, by the agent's id. Left out on the page of one factory, which need not say it. */
  factoryOf?: ReadonlyMap<string, FactoryRef>;
  /** An agent moved to another factory. Left out, none can be moved here. */
  onMoved?: (() => void) | undefined;
  /** Shown in place of the rows while they are read, or when they could not be. */
  failure?: ReactNode;
}

export function AgentList({
  agents,
  period,
  live,
  spend,
  factoryOf,
  onMoved,
  failure,
}: AgentListProps) {
  const router = useRouter();
  const table = useFitsTable();
  const [viewMode, setViewMode] = useState<ViewMode>('list');
  const [identity, setIdentity] = useState<IdentityFilter>('all');
  const [search, setSearch] = useState('');
  const [moving, setMoving] = useState<AgentListRow | null>(null);
  const onMove = useTenantLocked() || !onMoved ? undefined : setMoving;

  const startRun = useCallback(
    (agent: AgentListRow) => router.push(APP_ROUTES.chatWith(agent.slug)),
    [router],
  );
  const openAgent = (agent: AgentListRow) => router.push(APP_ROUTES.agents.detail(agent.slug));
  const columns = useMemo(
    () => agentColumns({ period, live, spend, factoryOf, onRun: startRun, onMove }),
    [period, live, spend, factoryOf, startRun, onMove],
  );

  // One search and one filter narrow the table, the cards and the narrow list alike.
  const inIdentity =
    identity === 'all' ? agents : agents.filter((a) => a.identityMode === identity);
  const query = search.trim();
  const shown = [...(query ? inIdentity.filter((a) => matchesSearch(a, query)) : inIdentity)].sort(
    (a, b) => a.name.localeCompare(b.name),
  );
  const filtered = query !== '' || identity !== 'all';
  const clearFilters = () => {
    setSearch('');
    setIdentity('all');
  };

  const identityFilter = (
    <SegmentedControl
      aria-label="Filter agents by identity mode"
      value={identity}
      onChange={(value) => setIdentity(value as IdentityFilter)}
      options={(['all', 'autonomous', 'delegated'] as const).map((value) => ({
        value,
        label: value === 'all' ? 'All' : value === 'autonomous' ? 'Autonomous' : 'Delegated',
        // With no list read there is no count to give.
        ...(!failure && {
          count:
            value === 'all' ? agents.length : agents.filter((a) => a.identityMode === value).length,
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
                liveRuns={live ? (live[row.id] ?? 0) : null}
                spend={spend ? (spend.byAgent[row.slug] ?? 0) : null}
                factory={factoryOf?.get(row.id)}
                origin={factoryOf !== undefined}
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
                liveRuns={live ? (live[agent.id] ?? 0) : null}
                spend={spend ? (spend.byAgent[agent.slug] ?? 0) : null}
                factory={factoryOf?.get(agent.id)}
                origin={factoryOf !== undefined}
                onRun={startRun}
              />
            ))}
          </Grid>
        )}
      </Stack>
    );

  return (
    <>
      {list}
      {moving && (
        <MoveAgentDialog
          agent={moving}
          onClose={() => setMoving(null)}
          onMoved={() => {
            setMoving(null);
            onMoved?.();
          }}
        />
      )}
    </>
  );
}
