'use client';

/** @tier 3 — integrations-scoped. The tenant's integrations, problems first. */

import { useCallback, useEffect, useMemo, useState } from 'react';
import { useRouter } from 'next/navigation';
import {
  Button,
  DataTable,
  EmptyState,
  Icon,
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
  useIsDesktop,
} from '@keelgate/components';
import { loadErrorMessage } from '@keelgate/lib/load-error';
import { APP_ROUTES } from '@keelgate/lib/routing';
import type {
  Integration,
  IntegrationLinkCounts,
  IntegrationProvider,
  IntegrationSetup,
} from '@keelgate/shared/api';
import { useHasScope } from '../../_components/permissions-provider';
import { useLoad } from '../_hooks/use-load';
import { isFormProvider } from '../_providers';
import { fetchIntegrations, fetchIntegrationSetups } from '../_services/integrations-api';
import { ChooseProviderDialog } from './choose-provider-dialog';
import { ConnectGithubDialog } from './connect-github-dialog';
import { ConnectProviderDialog } from './connect-provider-dialog';
import { IntegrationStatus } from './integration-status';
import { UnfinishedSetups } from './unfinished-setups';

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

/** Why an empty list is empty, and what the reader can do about it. */
function emptyWords(canConnect: boolean, apiAuthoring: boolean): string {
  if (canConnect) {
    return 'Connect GitHub, Slack, GitLab, Plane, Atlassian or ServiceNow so that events start agents and agents can work there.';
  }
  return apiAuthoring
    ? 'An admin can connect integrations here, or declare them in files.'
    : 'Integrations in this organization are managed in files.';
}

/** The setups that were started and not finished. Read only by someone who can finish them. */
function useSetups(enabled: boolean) {
  const [attempt, setAttempt] = useState(0);
  const [setups, setSetups] = useState<IntegrationSetup[]>([]);
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    if (!enabled) return;
    const controller = new AbortController();
    void fetchIntegrationSetups(controller.signal).then((result) => {
      if (controller.signal.aborted) return;
      setFailed(result.error !== null);
      setSetups(result.data?.setups ?? []);
    });
    return () => controller.abort();
  }, [enabled, attempt]);
  const reload = useCallback(() => setAttempt((n) => n + 1), []);
  return { setups: enabled ? setups : [], failed: enabled && failed, reload };
}

export function IntegrationsPage() {
  const router = useRouter();
  const fitsTable = useFitsTable();
  const [attempt, setAttempt] = useState(0);
  const load = useLoad('', fetchIntegrations, attempt);
  const [filter, setFilter] = useState('all');
  const isDesktop = useIsDesktop();
  const canWrite = useHasScope('platform:integrations:write');
  const apiAuthoring = load.status === 'ready' && load.data.apiAuthoring;
  const canConnect = canWrite && apiAuthoring;
  const unfinished = useSetups(canConnect);
  // `choose` asks which system; a provider opens its dialog.
  const [connecting, setConnecting] = useState<'choose' | IntegrationProvider | null>(null);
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
  const closeConnect = () => {
    setConnecting(null);
    // A setup that reached the server stays when the dialog closes.
    unfinished.reload();
  };
  const connectButton = canConnect ? (
    <Button size={isDesktop ? 'sm' : 'lg'} onClick={() => setConnecting('choose')}>
      <Icon name="plus" size="2xs" />
      Connect
    </Button>
  ) : undefined;
  const above = (
    <>
      {unfinished.failed && (
        <Stack direction="horizontal" align="center" gap="snug" wrap role="alert">
          <Text size="supporting" color="status-error">
            Unfinished setups did not load.
          </Text>
          <Button variant="ghost" size="sm" onClick={unfinished.reload}>
            Try again
          </Button>
        </Stack>
      )}
      <UnfinishedSetups setups={unfinished.setups} onChanged={unfinished.reload} />
      {connecting === 'choose' && (
        <ChooseProviderDialog onChoose={setConnecting} onClose={() => setConnecting(null)} />
      )}
      {connecting === 'github' && <ConnectGithubDialog onClose={closeConnect} />}
      {connecting !== null && connecting !== 'choose' && isFormProvider(connecting) && (
        <ConnectProviderDialog provider={connecting} onClose={closeConnect} />
      )}
    </>
  );

  if (integrations.length === 0) {
    return (
      <Stack gap="comfortable">
        {above}
        <EmptyState
          icon="network"
          title="No integrations yet"
          description={emptyWords(canConnect, load.data.apiAuthoring)}
          {...(connectButton && { action: connectButton })}
        />
      </Stack>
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

  const list = fitsTable ? (
    <DataTable
      {...shared}
      {...(connectButton && { toolbarActions: connectButton })}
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

  return (
    <Stack gap="comfortable">
      {above}
      {!fitsTable && connectButton && <Stack>{connectButton}</Stack>}
      {list}
    </Stack>
  );
}
