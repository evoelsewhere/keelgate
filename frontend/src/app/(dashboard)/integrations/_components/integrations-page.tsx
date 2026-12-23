'use client';

/** @tier 3 — integrations-scoped. The tenant's integrations, problems first. Read-only. */

import { useCallback, useMemo, useState } from 'react';
import { useRouter } from 'next/navigation';
import {
  Button,
  DataTable,
  EmptyState,
  SegmentedControl,
  Skeleton,
  Stack,
  Text,
} from '@keelgate/hades';
import type { DataTableColumn } from '@keelgate/hades';
import {
  ACCOUNT_KIND,
  PROVIDER_LABEL,
  ProviderLogo,
  RecordCard,
  RecordList,
  ScrollRow,
  useFitsTable,
} from '@keelgate/components';
import { loadErrorMessage } from '@keelgate/lib/load-error';
import { APP_ROUTES } from '@keelgate/lib/routing';
import type { Integration, IntegrationLinkCounts } from '@keelgate/shared/api';
import { useLoad } from '../_hooks/use-load';
import { fetchIntegrations } from '../_services/integrations-api';
import { IntegrationStatus } from './integration-status';

/** From this many integrations on, the list has a search field. */
const SEARCH_FROM = 6;

function matchesSearch(row: Integration, q: string): boolean {
  return `${row.name} ${PROVIDER_LABEL[row.provider]} ${row.display_name}`
    .toLowerCase()
    .includes(q.toLowerCase());
}

/** The integrations a reader has to act on lead the list, then the rest by name. */
function needsAttentionFirst(integrations: Integration[]): Integration[] {
  return [...integrations].sort(
    (a, b) =>
      Number(b.fault !== undefined) - Number(a.fault !== undefined) ||
      a.display_name.localeCompare(b.display_name),
  );
}

function Count({ value }: { value: number }) {
  return (
    <Text size="supporting" tabular align="end" color={value === 0 ? 'subtle' : 'foreground'}>
      {value.toLocaleString('en-US')}
    </Text>
  );
}

/** "8 of 12", or null where account linking is off. */
function linkedText(row: Integration, counts: IntegrationLinkCounts): string | null {
  if (!row.account_linking.enabled) return null;
  return `${counts.linked[row.name] ?? 0} of ${counts.members}`;
}

/** "5 triggers, 5 agents, 8 of 12 people linked". */
function usageLine(row: Integration, counts: IntegrationLinkCounts | null): string {
  const linked = counts && linkedText(row, counts);
  return [
    `${row.triggers.toLocaleString('en-US')} ${row.triggers === 1 ? 'trigger' : 'triggers'}`,
    `${row.agents.toLocaleString('en-US')} ${row.agents === 1 ? 'agent' : 'agents'}`,
    linked ? `${linked} people linked` : null,
  ]
    .filter(Boolean)
    .join(', ');
}

const COLUMNS: DataTableColumn<Integration>[] = [
  {
    id: 'integration',
    header: 'Integration',
    locked: true,
    gridWidth: 'minmax(0, 1fr)',
    minWidth: '16rem',
    sortable: true,
    sortAccessor: (row) => row.display_name,
    cell: (row) => (
      <Stack direction="horizontal" align="center" gap="cozy" grow minWidth="none">
        <ProviderLogo provider={row.provider} />
        <Stack gap="none" grow minWidth="none">
          <Text size="supporting" weight="emphasis" truncate title={row.display_name}>
            {row.display_name}
          </Text>
          <Text size="caption" color="muted" truncate>
            {ACCOUNT_KIND[row.provider]}
          </Text>
        </Stack>
      </Stack>
    ),
  },
  {
    id: 'status',
    header: 'Status',
    locked: true,
    gridWidth: 'minmax(0, 1fr)',
    minWidth: '12rem',
    cell: (row) => (
      <Stack gap="none" minWidth="none">
        <IntegrationStatus integration={row} />
        {row.fault && (
          <Text size="caption" color="muted" truncate title={row.fault.reason}>
            {row.fault.reason}
          </Text>
        )}
      </Stack>
    ),
  },
  {
    id: 'triggers',
    header: 'Triggers',
    locked: true,
    align: 'right',
    gridWidth: '6rem',
    minWidth: '5rem',
    cell: (row) => <Count value={row.triggers} />,
  },
  {
    id: 'agents',
    header: 'Agents',
    locked: true,
    align: 'right',
    gridWidth: '6rem',
    minWidth: '5rem',
    cell: (row) => <Count value={row.agents} />,
  },
];

function peopleColumn(counts: IntegrationLinkCounts): DataTableColumn<Integration> {
  return {
    id: 'people',
    header: 'People linked',
    locked: true,
    align: 'right',
    gridWidth: '9rem',
    minWidth: '8rem',
    cell: (row) => (
      <Text
        size="supporting"
        tabular
        align="end"
        color={(counts.linked[row.name] ?? 0) === 0 ? 'subtle' : 'foreground'}
      >
        {linkedText(row, counts) ?? 'Linking off'}
      </Text>
    ),
  };
}

export function IntegrationsPage() {
  const router = useRouter();
  const fitsTable = useFitsTable();
  // Each try is a new read: the name is not sent anywhere.
  const [attempt, setAttempt] = useState(0);
  const load = useLoad(String(attempt), fetchIntegrations);
  const [filter, setFilter] = useState('all');
  const linkCounts = load.status === 'ready' ? load.data.linkCounts : null;
  const integrations = useMemo(
    () => (load.status === 'ready' ? needsAttentionFirst(load.data.integrations) : []),
    [load],
  );
  // The people column needs the tenant's people, which not every reader of this page can see.
  const columns = useMemo(
    () => (linkCounts === null ? COLUMNS : [...COLUMNS, peopleColumn(linkCounts)]),
    [linkCounts],
  );
  const open = useCallback(
    (row: Integration) => router.push(APP_ROUTES.integrations.detail(row.name)),
    [router],
  );

  if (load.status === 'loading') {
    return (
      <Stack gap="snug" aria-busy="true">
        {[1, 2, 3].map((row) => (
          <Skeleton key={row} shape="block" width="full" size="md" />
        ))}
      </Stack>
    );
  }
  if (load.status === 'error') {
    return (
      <Stack role="alert">
        <EmptyState
          icon="triangle-alert"
          title="Integrations did not load"
          description={loadErrorMessage(load.error.status, 'integrations')}
          action={
            <Button variant="outline" onClick={() => setAttempt((n) => n + 1)}>
              Try again
            </Button>
          }
        />
      </Stack>
    );
  }
  if (integrations.length === 0) {
    return (
      <EmptyState
        icon="network"
        title="No integrations yet"
        description="An admin declares integrations in the configuration."
      />
    );
  }

  const faulty = integrations.filter((row) => row.fault !== undefined);
  const narrowed = filter === 'attention' && faulty.length > 0;
  const shown = narrowed ? faulty : integrations;
  const filters =
    faulty.length > 0 ? (
      <SegmentedControl
        aria-label="Filter integrations by status"
        value={filter}
        onChange={setFilter}
        options={[
          { value: 'all', label: 'All', count: integrations.length },
          { value: 'attention', label: 'Needs attention', count: faulty.length },
        ]}
      />
    ) : undefined;
  const shared = {
    noun: 'integrations',
    ...(integrations.length >= SEARCH_FROM && {
      searchPlaceholder: 'Search integrations…',
      searchFn: matchesSearch,
    }),
    filtered: narrowed,
    onClearFilters: () => setFilter('all'),
    filteredEmptyMessage: 'No integrations match',
  };

  return fitsTable ? (
    <DataTable
      {...shared}
      data={shown}
      columns={columns}
      getRowKey={(row) => row.name}
      columnToggle={false}
      quickFilters={filters}
      onRowClick={open}
      rowLabel={(row) => `Open ${row.name}`}
    />
  ) : (
    <RecordList
      {...shared}
      data={shown}
      getRowKey={(row) => row.name}
      toolbar={filters && <ScrollRow>{filters}</ScrollRow>}
      renderItem={(row) => (
        <RecordCard
          title={row.display_name}
          leading={<ProviderLogo provider={row.provider} />}
          subtitle={
            // Wraps: why a row needs attention is not to be cut.
            <Text size="caption" color="muted" style={{ overflowWrap: 'anywhere' }}>
              {row.fault?.reason ?? ACCOUNT_KIND[row.provider]}
            </Text>
          }
          trailing={<IntegrationStatus integration={row} />}
          footer={
            <Text size="caption" color="muted">
              {usageLine(row, linkCounts)}
            </Text>
          }
          onClick={() => open(row)}
          label={`Open ${row.name}`}
        />
      )}
    />
  );
}
