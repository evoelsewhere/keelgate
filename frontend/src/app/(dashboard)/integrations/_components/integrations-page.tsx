'use client';

/** @tier 3 — integrations-scoped. The tenant's integrations: a fault if one has it, and what uses each. Read-only. */

import { useMemo } from 'react';
import { useRouter } from 'next/navigation';
import { Alert, DataTable, EmptyState, Skeleton, Stack, StatusDot, Text } from '@keelgate/hades';
import type { DataTableColumn } from '@keelgate/hades';
import {
  ACCOUNT_KIND,
  PROVIDER_LABEL,
  ProviderLogo,
  RecordCard,
  RecordList,
  useIsDesktop,
} from '@keelgate/components';
import { loadErrorMessage } from '@keelgate/lib/load-error';
import { APP_ROUTES } from '@keelgate/lib/routing';
import type { Integration, IntegrationLinkCounts } from '@keelgate/shared/api';
import { useLoad } from '../_hooks/use-load';
import { fetchIntegrations } from '../_services/integrations-api';
import { faultVariant } from '../_types';

function integrationMatchesSearch(row: Integration, q: string): boolean {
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

/** A count in a column: a quiet dash at zero. */
function Count({ value }: { value: number }) {
  return (
    <Text size="supporting" tabular color={value === 0 ? 'subtle' : 'foreground'}>
      {value === 0 ? '–' : value.toLocaleString('en-US')}
    </Text>
  );
}

/** The fault's reason beside a status dot, or the kind of account when there is none. */
function FaultOrKind({ row }: { row: Integration }) {
  const { fault } = row;
  // A fault takes the place of the kind line: it is the one thing to read on that row.
  if (fault === undefined) {
    return (
      <Text size="caption" color="muted" truncate>
        {ACCOUNT_KIND[row.provider]}
      </Text>
    );
  }
  return (
    <Stack direction="horizontal" align="center" gap="snug" minWidth="none">
      <StatusDot status={faultVariant(fault) === 'error' ? 'error' : 'degraded'} size="sm" />
      <Text size="caption" weight="emphasis" truncate title={fault.reason}>
        {fault.reason}
      </Text>
    </Stack>
  );
}

function linkedText(row: Integration, counts: IntegrationLinkCounts): string | null {
  // An integration with account linking off has no linked count.
  if (!row.account_linking.enabled) return null;
  return `${counts.linked[row.name] ?? 0} of ${counts.members}`;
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
        <Stack gap="tight" grow minWidth="none">
          <Text size="body" weight="emphasis" truncate title={row.display_name}>
            {row.display_name}
          </Text>
          <FaultOrKind row={row} />
        </Stack>
      </Stack>
    ),
  },
  {
    id: 'triggers',
    header: 'Triggers',
    locked: true,
    align: 'right',
    gridWidth: '7rem',
    minWidth: '5rem',
    cell: (row) => <Count value={row.triggers} />,
  },
  {
    id: 'agents',
    header: 'Agents',
    locked: true,
    align: 'right',
    gridWidth: '7rem',
    minWidth: '5rem',
    cell: (row) => <Count value={row.agents} />,
  },
];

function peopleColumn(counts: IntegrationLinkCounts): DataTableColumn<Integration> {
  return {
    id: 'people',
    header: 'Linked',
    locked: true,
    align: 'right',
    gridWidth: '9rem',
    minWidth: '7rem',
    cell: (row) => {
      const text = linkedText(row, counts);
      if (text === null) return null;
      return (
        <Text
          size="supporting"
          tabular
          color={(counts.linked[row.name] ?? 0) === 0 ? 'subtle' : 'foreground'}
        >
          {text}
        </Text>
      );
    },
  };
}

/** The count of integrations, and how many of them need action. It leads the page. */
function IntegrationsSummary({
  integrations,
  showCount,
}: {
  integrations: Integration[];
  /** The narrow list prints its own count, so it leaves this one out. */
  showCount: boolean;
}) {
  const faulty = integrations.filter((row) => row.fault !== undefined);
  const failing = faulty.filter((row) => row.fault && faultVariant(row.fault) === 'error').length;
  if (!showCount && faulty.length === 0) return null;
  return (
    <Stack
      direction="horizontal"
      align="center"
      gap="comfortable"
      wrap
      data-slot="integrations-summary"
    >
      {showCount && (
        <Text size="supporting" weight="emphasis">
          {integrations.length === 1 ? '1 integration' : `${integrations.length} integrations`}
        </Text>
      )}
      {faulty.length > 0 && (
        <Stack direction="horizontal" align="center" gap="tight">
          <StatusDot status={failing > 0 ? 'error' : 'degraded'} size="sm" />
          <Text size="caption" weight="emphasis" tabular>
            {faulty.length} need{faulty.length === 1 ? 's' : ''} attention
          </Text>
        </Stack>
      )}
    </Stack>
  );
}

export function IntegrationsPage() {
  const router = useRouter();
  const isDesktop = useIsDesktop();
  const load = useLoad('', fetchIntegrations);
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
  const open = (row: Integration) => router.push(APP_ROUTES.integrations.detail(row.name));

  return (
    <Stack gap="comfortable">
      {load.status === 'loading' ? (
        <Skeleton shape="block" width="full" size="xl" />
      ) : load.status === 'error' ? (
        <Alert variant="error">{loadErrorMessage(load.error.status, 'integrations')}</Alert>
      ) : integrations.length === 0 ? (
        <EmptyState
          icon="network"
          title="No integrations"
          description="Declare an Integration resource in your configuration repository to add one."
        />
      ) : isDesktop ? (
        <>
          <IntegrationsSummary integrations={integrations} showCount />
          <DataTable
            data={integrations}
            columns={columns}
            getRowKey={(row) => row.name}
            noun="integrations"
            searchPlaceholder="Search integrations…"
            searchFn={integrationMatchesSearch}
            columnToggle={false}
            filteredEmptyMessage="No integrations match your search."
            onRowClick={open}
            rowLabel={(row) => `Open ${row.name}`}
          />
        </>
      ) : (
        <>
          <IntegrationsSummary integrations={integrations} showCount={false} />
          <RecordList
            data={integrations}
            getRowKey={(row) => row.name}
            noun="integrations"
            searchPlaceholder="Search integrations…"
            searchFn={integrationMatchesSearch}
            filteredEmptyMessage="No integrations match your search."
            renderItem={(row) => (
              <RecordCard
                title={row.display_name}
                subtitle={<FaultOrKind row={row} />}
                fields={[
                  { label: 'Triggers', value: row.triggers.toLocaleString('en-US') },
                  { label: 'Agents', value: row.agents.toLocaleString('en-US') },
                  ...(linkCounts && linkedText(row, linkCounts)
                    ? [{ label: 'Linked', value: linkedText(row, linkCounts) ?? '' }]
                    : []),
                ]}
                onClick={() => open(row)}
                label={`Open ${row.name}`}
              />
            )}
          />
        </>
      )}
    </Stack>
  );
}
