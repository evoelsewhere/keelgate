'use client';

/** @tier 3 — connections-scoped, used by integrations-tabs. The connections list on the Integrations page's Connections tab. */

import { useMemo, useState } from 'react';
import { useRouter, useSearchParams } from 'next/navigation';
import { Alert, Button, DataTable, EmptyState, Icon, Stack, Text } from '@keelgate/hades';
import type { DataTableColumn } from '@keelgate/hades';
import {
  adapterProvider,
  DeleteItemDialog,
  IntegrationMark,
  ItemStateWords,
  RecordCard,
  RecordList,
  scopeColumnFilter,
  useFitsTable,
  useRefreshWhileConnecting,
} from '@keelgate/components';
import type { IntegrationSummary } from '@keelgate/components';
import { CONNECTION_PARAM, INTEGRATIONS_TAB_PARAM } from '@keelgate/lib/routing';
import { adapterLabel } from '../_types';
import type { ConnectionRow } from '../_types';
import { useHasScope, useTenantLocked } from '../../_components/permissions-provider';
import { ConnectionDetailModal, type ConnectionChangeKind } from './connection-detail-modal';
import { ConnectionFormDialog } from './connection-form-dialog';
import { ReplaceConnectionCredentialDialog } from './replace-connection-credential-dialog';
import { UsedByList } from './used-by-list';
import { actionCount } from './action-groups';

interface ConnectionsPageProps {
  rows: ConnectionRow[];
  error: string | null;
  /** Why the "used by" column is empty, when the agents could not be read. */
  usedByError?: string | null;
  /** The integrations by name, for the display name on an owned connection's mark. */
  integrations?: ReadonlyMap<string, IntegrationSummary>;
  /** False when the tenant takes its changes from files. */
  apiAuthoring?: boolean;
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
          {!row.integration && <ItemStateWords item={row.item} />}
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
  apiAuthoring = true,
}: ConnectionsPageProps) {
  const holdsWrite = useHasScope('platform:connections:write');
  const locked = useTenantLocked();
  const canChange = holdsWrite && apiAuthoring && !locked && !error;
  const [adding, setAdding] = useState(false);
  const [change, setChange] = useState<ConnectionChangeKind | null>(null);
  useRefreshWhileConnecting(rows.some((row) => row.item?.state === 'connecting'));
  const fitsTable = useFitsTable();
  const router = useRouter();
  // A link to the Connections tab with `?connection=<name>` opens that connection's detail.
  const params = useSearchParams();
  const linked =
    params.get(INTEGRATIONS_TAB_PARAM) === 'connections' ? params.get(CONNECTION_PARAM) : null;
  // By name, so that the detail follows the rows as they are read again.
  const [selectedName, setSelectedName] = useState<string | null>(
    () => rows.find((row) => row.name === linked)?.name ?? null,
  );
  const selectedConnection = rows.find((row) => row.name === selectedName) ?? null;
  const setSelectedConnection = (row: ConnectionRow) => setSelectedName(row.name);
  // A link that arrives while the page waits on another tab opens its detail too.
  // A row picked by hand stays open when no link arrives.
  const [seenLinked, setSeenLinked] = useState(linked);
  if (linked !== seenLinked) {
    setSeenLinked(linked);
    const row = rows.find((r) => r.name === linked);
    if (row) setSelectedName(row.name);
  }
  // Closing drops the param, so a later visit to the page does not open the detail again.
  const closeDetail = () => {
    setSelectedName(null);
    setChange(null);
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
            {row.integration ? (
              <IntegrationMark
                integration={row.integration}
                provider={adapterProvider(row.adapter)}
                displayName={integrations.get(row.integration)?.displayName}
              />
            ) : (
              <ItemStateWords item={row.item} />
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

  const addButton = canChange && (
    <Button variant="outline" onClick={() => setAdding(true)}>
      <Icon name="plus" size="2xs" />
      Add connection
    </Button>
  );
  const changed = selectedConnection?.item;
  const saved = () => {
    setChange(null);
    router.refresh();
  };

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
          description={
            canChange
              ? 'Add one here, declare it in the configuration, or add an integration.'
              : 'An admin declares connections in the configuration, or adds an integration.'
          }
          {...(addButton && { action: addButton })}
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
          toolbarActions={addButton || undefined}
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
          {...(addButton && { toolbar: <Stack direction="horizontal">{addButton}</Stack> })}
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
        connection={change ? null : selectedConnection}
        canChange={canChange}
        onChange={setChange}
        displayName={
          selectedConnection?.integration
            ? integrations.get(selectedConnection.integration)?.displayName
            : undefined
        }
        usedByError={usedByError}
        onClose={closeDetail}
      />

      {adding && (
        <ConnectionFormDialog
          onClose={() => setAdding(false)}
          onSaved={() => {
            setAdding(false);
            router.refresh();
          }}
        />
      )}
      {changed && change === 'edit' && (
        <ConnectionFormDialog
          connection={changed}
          onClose={() => setChange(null)}
          onSaved={saved}
        />
      )}
      {changed && change === 'credential' && (
        <ReplaceConnectionCredentialDialog
          connection={changed}
          onClose={() => setChange(null)}
          onSaved={saved}
        />
      )}
      {changed && change === 'delete' && (
        <DeleteItemDialog
          kind="connections"
          name={changed.name}
          title={`Delete ${changed.name}`}
          description="Its stored credential is removed. This cannot be undone."
          onClose={() => setChange(null)}
          onDeleted={() => {
            closeDetail();
            router.refresh();
          }}
        />
      )}
    </Stack>
  );
}
