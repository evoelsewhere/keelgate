'use client';

/**
 * @tier 3 — keys-scoped. The API keys page without its dialogs or server actions: the header, one
 * row per key with its state in words, and the empty and error states. `KeysTab` owns the state
 * and the dialogs.
 */
import { useMemo, useState } from 'react';
import Link from 'next/link';
import {
  Anchor,
  Button,
  EmptyState,
  Icon,
  SegmentedControl,
  Stack,
  StatusDot,
  Text,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@keelgate/hades';
import {
  PageHeader,
  RecordCard,
  RecordList,
  ScrollRow,
  SmartTable,
  useFitsTable,
  useNow,
  useTimeZone,
} from '@keelgate/components';
import type { DataTableColumn } from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import type { PAT } from '@keelgate/shared/api';
import { useBrand } from '@keelgate/theme/brand-provider';
import { fmtDate, fmtNumCompact } from '@keelgate/utils';
import { KeyMenu } from './key-menu';
import { keyStatus, lastUsedWords, permissionWords, type KeyStatus } from './key-words';

export interface KeyRow extends PAT {
  /** Model calls; the other services keep no figures per key. Left out when the usage did not load. */
  requests?: number;
  /** The last model call: undefined when there was none, null when the usage did not load. */
  lastUsedAt?: string | null;
}

export interface KeysViewProps {
  keys: KeyRow[];
  error: string | null;
  /** The key whose revoke is in flight. */
  revokingId: string | null;
  onCreate: () => void;
  onRevoke: (key: KeyRow) => void;
  onEditScopes: (key: KeyRow) => void;
  /** Loads the page again after a failure. */
  onRetry: () => void;
}

/** From this many keys on, the list has a search field and state filters. */
const SEARCH_FROM = 6;

const NOT_AVAILABLE = 'Not available';

interface Row extends KeyRow {
  status: KeyStatus;
  lastUsed: string;
}

/** The filter a state falls under: a key near its end is still active. */
const filterOf = ({ state }: KeyStatus) => (state === 'expiring' ? 'active' : state);

const FILTERS = [
  { value: 'active', label: 'Active' },
  { value: 'expired', label: 'Expired' },
  { value: 'revoked', label: 'Revoked' },
];

function StatusWords({ status }: { status: KeyStatus }) {
  return (
    <Stack direction="horizontal" align="center" gap="snug" minWidth="none">
      <StatusDot status={status.dot} size="sm" aria-hidden />
      <Text as="span" size="supporting">
        {status.label}
      </Text>
    </Stack>
  );
}

function Permissions({ scopes }: { scopes: string[] }) {
  if (scopes.length === 0) {
    return (
      <Text as="span" size="supporting" color="subtle">
        None
      </Text>
    );
  }
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <Stack minWidth="none" tabIndex={0}>
          <Text size="supporting" color="muted" truncate>
            {permissionWords(scopes)}
          </Text>
        </Stack>
      </TooltipTrigger>
      <TooltipContent>{scopes.join(', ')}</TooltipContent>
    </Tooltip>
  );
}

const requestsWords = (requests: number | undefined) =>
  requests === undefined ? NOT_AVAILABLE : fmtNumCompact(requests);

/** "48.2K model calls, last one today", as far as the usage loaded. */
function usageLine({ requests, lastUsed }: Row): string {
  if (requests === undefined) return 'Model calls not available';
  if (!requests || lastUsed === 'Never') return 'No model calls';
  return `${fmtNumCompact(requests)} model ${requests === 1 ? 'call' : 'calls'}, last one ${lowerDay(lastUsed)}`;
}

const lowerDay = (day: string) =>
  day === 'Today' || day === 'Yesterday' ? day.toLowerCase() : day;

function KeyCard({ row, menu }: { row: Row; menu: React.ReactNode }) {
  const [open, setOpen] = useState(false);
  return (
    <RecordCard
      title={row.name}
      subtitle={
        <Stack gap="tight" minWidth="none">
          <StatusWords status={row.status} />
          <Text size="caption" color="muted">
            {usageLine(row)}
          </Text>
        </Stack>
      }
      trailing={menu}
      label={`Permissions of ${row.name}`}
      onClick={() => setOpen((v) => !v)}
      expanded={open}
      footer={
        open ? (
          <Stack gap="tight">
            {row.scopes.length === 0 ? (
              <Text size="caption" color="muted">
                No permissions
              </Text>
            ) : (
              row.scopes.map((scope) => (
                <Text key={scope} size="caption" color="muted" mono>
                  {scope}
                </Text>
              ))
            )}
          </Stack>
        ) : undefined
      }
    />
  );
}

export function KeysView({
  keys,
  error,
  revokingId,
  onCreate,
  onRevoke,
  onEditScopes,
  onRetry,
}: KeysViewProps) {
  const fitsTable = useFitsTable();
  const { productName } = useBrand();
  const now = useNow();
  const timeZone = useTimeZone();
  const [filter, setFilter] = useState('all');

  const rows = useMemo<Row[]>(
    () =>
      keys.map((k) => ({
        ...k,
        status: keyStatus(k, now),
        lastUsed:
          k.lastUsedAt === null ? NOT_AVAILABLE : lastUsedWords(k.lastUsedAt, now, timeZone),
      })),
    [keys, now, timeZone],
  );
  const searchable = keys.length >= SEARCH_FROM;
  const shown =
    searchable && filter !== 'all' ? rows.filter((r) => filterOf(r.status) === filter) : rows;

  const menuOf = (row: Row) => (
    <KeyMenu
      id={row.id}
      name={row.name}
      usable={row.status.state === 'active' || row.status.state === 'expiring'}
      disabled={revokingId === row.id}
      onEditScopes={() => onEditScopes(row)}
      onRevoke={() => onRevoke(row)}
    />
  );

  const columns: DataTableColumn<Row>[] = [
    {
      id: 'name',
      header: 'Name',
      gridWidth: 'minmax(0, 1.5fr)',
      minWidth: '12rem',
      locked: true,
      sortable: true,
      sortAccessor: (r) => r.name,
      cell: (r) => (
        <Text size="supporting" weight="emphasis" truncate title={r.name}>
          {r.name}
        </Text>
      ),
    },
    {
      id: 'status',
      header: 'Status',
      gridWidth: '11rem',
      minWidth: '10rem',
      cell: (r) => <StatusWords status={r.status} />,
    },
    {
      id: 'permissions',
      header: 'Permissions',
      gridWidth: 'minmax(0, 1.5fr)',
      minWidth: '10rem',
      cell: (r) => <Permissions scopes={r.scopes} />,
    },
    {
      id: 'requests',
      header: 'Model calls',
      gridWidth: '7rem',
      minWidth: '7rem',
      align: 'right',
      sortable: true,
      sortAccessor: (r) => r.requests ?? -1,
      cell: (r) => (
        <Text size="supporting" color="muted" mono={r.requests !== undefined} tabular align="end">
          {requestsWords(r.requests)}
        </Text>
      ),
    },
    {
      id: 'lastUsed',
      header: 'Last model call',
      gridWidth: '8.5rem',
      minWidth: '8.5rem',
      sortable: true,
      sortAccessor: (r) => (r.lastUsedAt ? Date.parse(r.lastUsedAt) : 0),
      cell: (r) => (
        <Text size="supporting" color="muted">
          {r.lastUsed}
        </Text>
      ),
    },
    {
      id: 'expires',
      header: 'Expires',
      gridWidth: '7.5rem',
      minWidth: '7rem',
      sortable: true,
      sortAccessor: (r) => Date.parse(r.expires_at),
      cell: (r) => (
        <Text size="supporting" color="muted">
          {fmtDate(r.expires_at, timeZone)}
        </Text>
      ),
    },
    {
      id: 'actions',
      header: '',
      pinEnd: true,
      locked: true,
      gridWidth: '2.5rem',
      cell: menuOf,
    },
  ];

  const createButton = (
    <Button onClick={onCreate}>
      <Icon name="plus" size="2xs" />
      Create key
    </Button>
  );

  const nothing =
    error !== null ? (
      <Stack role="alert">
        <EmptyState
          bare
          icon="triangle-alert"
          title="Keys did not load"
          description={error}
          action={
            <Button variant="outline" onClick={onRetry}>
              Try again
            </Button>
          }
        />
      </Stack>
    ) : keys.length === 0 ? (
      <Stack gap="snug" align="center">
        <EmptyState
          bare
          icon="key"
          title="No API keys yet"
          description="Create one to connect a coding tool or a script."
          action={createButton}
        />
        <Anchor asChild>
          <Link href={APP_ROUTES.modelGateway.setup}>How to set up a tool</Link>
        </Anchor>
      </Stack>
    ) : undefined;

  const quickFilters = searchable ? (
    <SegmentedControl
      aria-label="Filter keys by status"
      value={filter}
      onChange={setFilter}
      options={[
        { value: 'all', label: 'All', count: rows.length },
        ...FILTERS.map((f) => ({
          ...f,
          count: rows.filter((r) => filterOf(r.status) === f.value).length,
        })).filter((f) => f.count > 0),
      ]}
    />
  ) : undefined;

  const shared = {
    noun: 'keys',
    ...(searchable && {
      searchPlaceholder: 'Search keys…',
      searchFn: (r: Row, q: string) =>
        r.name.toLowerCase().includes(q) || r.scopes.some((s) => s.toLowerCase().includes(q)),
    }),
    filtered: searchable && filter !== 'all',
    onClearFilters: () => setFilter('all'),
    filteredEmptyMessage: 'No keys match',
    bodyState: nothing,
  };

  return (
    <Stack gap="comfortable">
      <PageHeader
        title="API keys"
        description={`Keys let tools and scripts use ${productName} as you, with the permissions you give them.`}
        // With no key at all the empty state below offers it: one blue button, not two.
        primaryAction={error === null && keys.length === 0 ? undefined : createButton}
      />

      {fitsTable ? (
        <SmartTable
          {...shared}
          tableId="gatewayKeys"
          data={shown}
          columns={columns}
          getRowKey={(r) => r.id}
          defaultSortId="name"
          defaultSortDir="asc"
          quickFilters={quickFilters}
          columnToggle={searchable}
        />
      ) : (
        <RecordList
          {...shared}
          data={shown}
          getRowKey={(r) => r.id}
          sortBy={(r) => r.name}
          toolbar={quickFilters && <ScrollRow>{quickFilters}</ScrollRow>}
          renderItem={(row) => <KeyCard row={row} menu={menuOf(row)} />}
        />
      )}
    </Stack>
  );
}
