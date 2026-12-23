'use client';

/** @tier 3 — connections-scoped, used by integrations-tabs. The read-only connections list on the Integrations page's Connections tab. */

import { useMemo, useState } from 'react';
import { useRouter, useSearchParams } from 'next/navigation';
import { Alert, Button, DataTable, EmptyState, Stack, Text } from '@keelgate/hades';
import type { DataTableColumn } from '@keelgate/hades';
import {
  adapterProvider,
  IntegrationMark,
  RecordCard,
  RecordList,
  scopeColumnFilter,
  useFitsTable,
} from '@keelgate/components';
import type { IntegrationSummary } from '@keelgate/components';
import { CONNECTION_PARAM, INTEGRATIONS_TAB_PARAM } from '@keelgate/lib/routing';
import { adapterLabel } from '../_types';
import type { ConnectionRow } from '../_types';
import { ConnectionDetailModal } from './connection-detail-modal';
import { UsedByList } from './used-by-list';
import { actionCount } from './action-groups';

interface ConnectionsPageProps {
  rows: ConnectionRow[];
  error: string | null;
  /** Why the "used by" column is empty, when the agents could not be read. */
  usedByError?: string | null;
  /** The integrations by name, for the display name on an owned connection's mark. */
  integrations?: ReadonlyMap<string, IntegrationSummary>;
}

const NO_INTEGRATIONS: ReadonlyMap<string, IntegrationSummary> = new Map();

// ── Helpers ───────────────────────────────────────────────────────────────────

function connectionMatchesSearch(row: ConnectionRow, q: string): boolean {
  const lower = q.toLowerCase();
  return (
    row.name.toLowerCase().includes(lower) ||
    (row.integration?.toLowerCase().includes(lower) ?? false) ||
    row.adapter.toLowerCase().includes(lower) ||
    adapterLabel(row.adapter).toLowerCase().includes(lower) ||
    row.actions.some((a) => a.toLowerCase().includes(lower)) ||
    row.usedBy.some((u) => u.name.toLowerCase().includes(lower))
  );
}

/** "22 actions, used by 3 agents". */
function usageLine(row: ConnectionRow, usedByError: string | null): string {
  const agents = row.usedBy.length;
  const used = usedByError
    ? null
    : agents === 0
      ? 'not used'
      : `used by ${agents} ${agents === 1 ? 'agent' : 'agents'}`;
  return [actionCount(row.actions.length), used].filter(Boolean).join(', ');
}

/** One connection on a narrow screen: what it is and how much it grants to how many. */
function ConnectionCard({
  row,
  integrations,
  usedByError,
  onOpen,
}: {
  row: ConnectionRow;
  integrations: ReadonlyMap<string, IntegrationSummary>;
  usedByError: string | null;
  onOpen: () => void;
}) {
  return (
    <RecordCard
      title={row.name}
      subtitle={adapterLabel(row.adapter)}
      footer={
        <Stack direction="horizontal" align="center" justify="between" gap="snug" wrap>
          <Text size="caption" color="muted">
            {usageLine(row, usedByError)}
          </Text>
          {row.integration && (
            <Stack direction="horizontal" onClick={(e) => e.stopPropagation()} minWidth="none">
              <IntegrationMark
                integration={row.integration}
                provider={adapterProvider(row.adapter)}
                displayName={integrations.get(row.integration)?.displayName}
              />
            </Stack>
          )}
        </Stack>
      }
      onClick={onOpen}
      label={`View details for ${row.name}`}
    />
  );
}

// ── Component ─────────────────────────────────────────────────────────────────

export function ConnectionsPage({
  rows,
  error,
  usedByError = null,
  integrations = NO_INTEGRATIONS,
}: ConnectionsPageProps) {
  const fitsTable = useFitsTable();
  const router = useRouter();
  // A link to the Connections tab with `?connection=<name>` opens that connection's detail.
  const params = useSearchParams();
  const linked =
    params.get(INTEGRATIONS_TAB_PARAM) === 'connections' ? params.get(CONNECTION_PARAM) : null;
  const [selectedConnection, setSelectedConnection] = useState<ConnectionRow | null>(
    () => rows.find((row) => row.name === linked) ?? null,
  );
  // A link that arrives while the page waits on another tab opens its detail too.
  // A row picked by hand stays open when no link arrives.
  const [seenLinked, setSeenLinked] = useState(linked);
  if (linked !== seenLinked) {
    setSeenLinked(linked);
    const row = rows.find((r) => r.name === linked);
    if (row) setSelectedConnection(row);
  }
  // Closing drops the param, so a later visit to the page does not open the detail again.
  const closeDetail = () => {
    setSelectedConnection(null);
    const url = new URL(window.location.href);
    if (!url.searchParams.has(CONNECTION_PARAM)) return;
    url.searchParams.delete(CONNECTION_PARAM);
    window.history.replaceState(null, '', `${url.pathname}${url.search}`);
  };

  const columns = useMemo<DataTableColumn<ConnectionRow>[]>(
    () => [
      {
        id: 'name',
        header: 'Name',
        locked: true,
        sortable: true,
        sortAccessor: (row) => row.name,
        gridWidth: 'minmax(0, 1.5fr)',
        minWidth: '14rem',
        cell: (row) => (
          <Stack gap="tight" align="start" minWidth="none">
            <Text size="supporting" weight="emphasis" truncate title={row.name}>
              {row.name}
            </Text>
            {row.integration && (
              <IntegrationMark
                integration={row.integration}
                provider={adapterProvider(row.adapter)}
                displayName={integrations.get(row.integration)?.displayName}
              />
            )}
          </Stack>
        ),
      },
      {
        id: 'adapter',
        header: 'System',
        locked: true,
        sortable: true,
        sortAccessor: (row) => adapterLabel(row.adapter),
        gridWidth: '9rem',
        minWidth: '7rem',
        cell: (row) => (
          <Text size="supporting" truncate title={adapterLabel(row.adapter)}>
            {adapterLabel(row.adapter)}
          </Text>
        ),
      },
      {
        id: 'actions',
        header: 'Actions',
        locked: true,
        sortable: true,
        sortAccessor: (row) => row.actions.length,
        gridWidth: '9rem',
        minWidth: '8rem',
        filter: scopeColumnFilter(rows, (row) => row.actions),
        cell: (row) => (
          <Text size="supporting" color={row.actions.length === 0 ? 'subtle' : 'foreground'}>
            {actionCount(row.actions.length)}
          </Text>
        ),
      },
      {
        id: 'usedBy',
        header: 'Used by',
        locked: true,
        gridWidth: 'minmax(0, 2fr)',
        minWidth: '14rem',
        wrap: true,
        filter: {
          mode: 'client',
          searchable: true,
          // Keyed on slug, the unique field; two agent types can share a name.
          options: [
            ...new Map(
              rows.flatMap((row) => row.usedBy.map((u): [string, string] => [u.slug, u.name])),
            ).entries(),
          ]
            .sort(([, a], [, b]) => a.localeCompare(b))
            .map(([slug, name]) => ({ value: slug, label: name })),
          filterFn: (row, selected) => row.usedBy.some((u) => selected.has(u.slug)),
        },
        cell: (row) =>
          usedByError ? (
            <Text size="supporting" color="subtle">
              Not available
            </Text>
          ) : (
            <UsedByList usages={row.usedBy} />
          ),
      },
    ],
    [rows, integrations, usedByError],
  );

  return (
    <Stack gap="comfortable">
      {!error && usedByError && (
        <Alert variant="info">
          <Text size="caption">Agent usage is not shown. {usedByError}</Text>
        </Alert>
      )}

      {error ? (
        <Stack role="alert">
          <EmptyState
            icon="triangle-alert"
            title="Connections did not load"
            description={error}
            action={
              <Button variant="outline" onClick={() => router.refresh()}>
                Try again
              </Button>
            }
          />
        </Stack>
      ) : rows.length === 0 ? (
        <EmptyState
          icon="network"
          title="No connections yet"
          description="An admin declares connections in the configuration, or adds an integration."
        />
      ) : fitsTable ? (
        <DataTable
          data={rows}
          columns={columns}
          getRowKey={(row) => row.name}
          noun="connections"
          searchPlaceholder="Search connections…"
          searchFn={connectionMatchesSearch}
          defaultSortId="name"
          defaultSortDir="asc"
          columnToggle={false}
          filteredEmptyMessage="No connections match"
          onRowClick={setSelectedConnection}
          rowLabel={(row) => `View details for ${row.name}`}
        />
      ) : (
        <RecordList
          data={rows}
          getRowKey={(row) => row.name}
          noun="connections"
          searchPlaceholder="Search connections…"
          searchFn={connectionMatchesSearch}
          sortBy={(row) => row.name}
          filteredEmptyMessage="No connections match"
          renderItem={(row) => (
            <ConnectionCard
              row={row}
              integrations={integrations}
              usedByError={usedByError}
              onOpen={() => setSelectedConnection(row)}
            />
          )}
        />
      )}

      <ConnectionDetailModal
        connection={selectedConnection}
        displayName={
          selectedConnection?.integration
            ? integrations.get(selectedConnection.integration)?.displayName
            : undefined
        }
        usedByError={usedByError}
        onClose={closeDetail}
      />
    </Stack>
  );
}
