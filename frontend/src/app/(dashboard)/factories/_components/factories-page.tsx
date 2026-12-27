'use client';

/**
 * @tier 3: factories-scoped. The /factories page: the figures of the last 7 days, then every factory as a table from
 * 1100 px and as a row list below it. A new one is made here or imported from a repository.
 */

import { useCallback, useMemo, useState } from 'react';
import { useRouter } from 'next/navigation';
import {
  Alert,
  Button,
  Card,
  CardContent,
  EmptyState,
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
} from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import type { Factory } from '@keelgate/shared/api';
import { useHasScope, useSession, useTenantLocked } from '../../_components/permissions-provider';
import { useFactories } from '../_hooks/use-factories';
import { useFactoriesActivity } from '../_hooks/use-factories-activity';
import { useFactoryTriggers } from '../_hooks/use-factory';
import {
  FACTORY_FILTERS,
  factoryRow,
  matchesFactory,
  totalsOf,
  type FactoryFilter,
} from '../_lib/factory-rows';
import { applyImport } from '../_services/factories-api';
import { FactoriesFigures } from './factories-figures';
import { factoryColumns } from './factory-columns';
import { FactoryDialog } from './factory-dialog';
import { FactoryRecordCard } from './factory-record-card';
import { ImportDialog } from './imports/import-dialog';
import { useCanImport } from './use-can-import';

const WHAT = 'Teams of agents that work through a job together, and how they are doing.';
const FILTERS = Object.keys(FACTORY_FILTERS) as FactoryFilter[];

export function FactoriesPage() {
  const router = useRouter();
  const wide = useIsWide();
  const table = useFitsTable();
  const { factories, error, refresh } = useFactories();
  const { triggers } = useFactoryTriggers();
  const figures = useFactoriesActivity(
    useMemo(() => (factories ?? []).map((f) => f.id), [factories]),
  );
  const canWrite = useCanImport();
  const canMake = useHasScope('factories:create') || canWrite;
  const locked = useTenantLocked();
  const { refresh: refreshSession } = useSession();
  const [dialog, setDialog] = useState<'new' | 'import' | null>(null);
  const [filter, setFilter] = useState<FactoryFilter>('all');
  const [search, setSearch] = useState('');
  const [syncing, setSyncing] = useState<string | null>(null);
  const [problem, setProblem] = useState<string | null>(null);

  const rows = useMemo(
    () => (factories ?? []).map((f) => factoryRow(f, triggers, figures.get(f.id))),
    [factories, triggers, figures],
  );
  const total = totalsOf(rows).cost;

  const sync = useCallback(
    async (factory: Factory) => {
      setSyncing(factory.id);
      setProblem(null);
      const res = await applyImport(factory.id);
      setSyncing(null);
      if (!res.ok) setProblem(`${factory.name} did not sync: ${res.message}`);
      refresh();
    },
    [refresh],
  );
  const columns = useMemo(
    () => factoryColumns({ total, locked, syncing, onSync: (f) => void sync(f) }),
    [total, locked, syncing, sync],
  );

  // One search and one filter narrow the table and the narrow list alike.
  const query = search.trim();
  const shown = rows.filter(
    (row) => FACTORY_FILTERS[filter].takes(row) && (!query || matchesFactory(row, query)),
  );
  const clearFilters = () => {
    setSearch('');
    setFilter('all');
  };
  const open = (id: string) => router.push(APP_ROUTES.factories.detail(id));

  const newButton = (
    <PermissionHint allowed={canMake} action="create factories">
      <Button fullWidth={!wide} disabled={!canMake} onClick={() => setDialog('new')}>
        <Icon name="plus" size="xs" />
        New factory
      </Button>
    </PermissionHint>
  );
  const importButton = (
    <PermissionHint allowed={canWrite} action="import factories">
      <Button variant="outline" disabled={!canWrite} onClick={() => setDialog('import')}>
        Import
      </Button>
    </PermissionHint>
  );
  const none = factories !== null && factories.length === 0;

  // The list keeps what it read when a later read fails.
  const failure =
    factories !== null ? undefined : error ? (
      <Stack role="alert">
        <EmptyState
          bare
          icon="triangle-alert"
          title="Factories did not load"
          description={error}
          action={
            <Button variant="outline" size="sm" onClick={refresh}>
              Try again
            </Button>
          }
        />
      </Stack>
    ) : (
      <Stack gap="none" role="status" aria-label="Loading factories" aria-busy="true">
        {Array.from({ length: 4 }, (_, i) => (
          <Stack key={i} justify="center" style={{ height: 56 }}>
            <Skeleton shape="block" width="full" size="md" />
          </Stack>
        ))}
      </Stack>
    );

  const filters = (
    <SegmentedControl
      aria-label="Filter factories"
      value={filter}
      onChange={(value) => setFilter(value as FactoryFilter)}
      options={FILTERS.map((value) => ({
        value,
        label: FACTORY_FILTERS[value].label,
        // With no list read there is no count to give.
        ...(!failure && { count: rows.filter(FACTORY_FILTERS[value].takes).length }),
      }))}
    />
  );

  const list = table ? (
    <SmartTable
      tableId="factories"
      data={shown}
      columns={columns}
      getRowKey={(row) => row.factory.id}
      noun="factories"
      searchPlaceholder="Search factories…"
      searchFn={matchesFactory}
      searchQuery={search}
      onSearchChange={setSearch}
      filtered={filter !== 'all'}
      onClearFilters={clearFilters}
      defaultSortId="name"
      defaultSortDir="asc"
      quickFilters={filters}
      filteredEmptyMessage="No factories match"
      onRowClick={(row) => open(row.factory.id)}
      rowLabel={(row) => `Open ${row.factory.name}`}
      {...(failure && { bodyState: failure })}
    />
  ) : (
    <Stack gap="cozy">
      <Stack direction={{ base: 'vertical', md: 'horizontal' }} gap="snug" minWidth="none">
        <Input
          type="search"
          value={search}
          onChange={(e) => setSearch(e.target.value)}
          placeholder="Search factories…"
          aria-label="Search factories…"
          startAdornment={<Icon name="search" size="2xs" label="" />}
        />
        <ScrollRow>{filters}</ScrollRow>
      </Stack>
      {failure ? (
        <Card>
          <CardContent padded>{failure}</CardContent>
        </Card>
      ) : (
        <RecordList
          data={shown}
          getRowKey={(row) => row.factory.id}
          noun="factories"
          // The filter's "All" already counts them.
          showCount={false}
          filtered={query !== '' || filter !== 'all'}
          onClearFilters={clearFilters}
          emptyMessage="No factories match"
          filteredEmptyMessage="No factories match"
          renderItem={(row) => <FactoryRecordCard row={row} onOpen={() => open(row.factory.id)} />}
        />
      )}
    </Stack>
  );

  return (
    <Stack gap="comfortable">
      <PageHeader
        title="Factories"
        description={WHAT}
        // Where there is none yet, the empty state offers them, so they show once and do not move under the pointer.
        {...(!locked &&
          (factories?.length || error) && {
            primaryAction: newButton,
            actions: importButton,
          })}
      />
      {locked && <ManagedInGitCallout subject="Agents in this tenant" />}
      {problem && <Alert variant="error">{problem}</Alert>}

      {none ? (
        <EmptyState
          icon="place-factories"
          title="No factories yet"
          description="A factory is a team of agents, with the triggers that start them. They work through a job together: one writes, another checks, a person decides. Make one here, or import one from a GitHub repository."
          {...(!locked && {
            action: (
              <Stack direction="horizontal" gap="snug" justify="center" wrap>
                {newButton}
                {importButton}
              </Stack>
            ),
          })}
        />
      ) : (
        <>
          {!failure && <FactoriesFigures rows={rows} />}
          {list}
        </>
      )}

      {dialog === 'new' && (
        <FactoryDialog
          onClose={() => setDialog(null)}
          onSaved={(made) => {
            // Who makes a factory manages it, which the session does not say yet.
            refreshSession?.();
            open(made.id);
          }}
        />
      )}
      {dialog === 'import' && (
        <ImportDialog
          onClose={() => setDialog(null)}
          onImported={(imported) => open(imported.id)}
          onUnanswered={refresh}
        />
      )}
    </Stack>
  );
}
