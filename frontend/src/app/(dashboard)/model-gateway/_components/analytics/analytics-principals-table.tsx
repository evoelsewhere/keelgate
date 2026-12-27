'use client';

import { useCallback, useEffect, useMemo, useState } from 'react';
import { useRouter } from 'next/navigation';
import { Badge, Button, NativeSelect, Skeleton, Stack, Text } from '@keelgate/hades';
import { LocalTime, RecordCard, RecordList, SmartTable, useFitsTable } from '@keelgate/components';
import type { DataTableColumn } from '@keelgate/components';
import { ApiRoute, APP_ROUTES } from '@keelgate/lib/routing';
import type {
  AnalyticsDays,
  AnalyticsPrincipalsPageResponse,
  PrincipalUsageRow,
} from '../../_types';
import { agentNameFromPrincipalId, fmtNum } from '@keelgate/utils';
import { fmtSpend } from './chart-format';
import { StatusLabel } from './status-label';
import { StatusNotice } from './status-notice';

// principalUsageHref builds the admin drill-down destination for a
// Principals table row. Only principal_id is carried — display_name/email
// are resolved server-side on the drill-down page itself (keyed off the
// trusted path param) rather than trusted from client-supplied query params,
// which were spoofable and leaked PII (email) into the URL/browser
// history/logs.
function principalUsageHref(row: PrincipalUsageRow): string {
  return APP_ROUTES.modelGateway.analyticsPrincipal(row.principal_id);
}

// Maps DataTable column IDs to the sort_by keys accepted by the backend.
// Columns absent from this map are not sortable server-side.
const SORT_KEY: Record<string, string> = {
  requests: 'requests',
  totalTokens: 'tokens',
  promptTokens: 'prompt_tokens',
  completionTokens: 'completion_tokens',
  cost: 'cost',
  errorRate: 'error_rate',
  latency: 'avg_latency',
  lastActive: 'last_active',
};

// ── Hook ──────────────────────────────────────────────────────────────────────

/** The sort the table opens with; the first fetch and the sort indicator both read it. */
const INITIAL_SORT = { column: 'cost', by: 'cost', order: 'desc' } as const;

function useAnalyticsPrincipals(days: AnalyticsDays) {
  const [page, setPage] = useState(1);
  const [sortBy, setSortBy] = useState<string>(INITIAL_SORT.by);
  const [sortOrder, setSortOrder] = useState<'asc' | 'desc'>(INITIAL_SORT.order);
  const [data, setData] = useState<AnalyticsPrincipalsPageResponse | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const load = useCallback(
    async (d: AnalyticsDays, p: number, by: string, order: 'asc' | 'desc') => {
      setLoading(true);
      setError(null);
      try {
        const r = await fetch(
          ApiRoute.analyticsPrincipals.GET({ days: d, page: p, sort_by: by, order }),
        );
        if (!r.ok) throw new Error(r.statusText);
        setData((await r.json()) as AnalyticsPrincipalsPageResponse);
      } catch (err) {
        setError(err instanceof Error ? err.message : 'Failed to load');
      } finally {
        setLoading(false);
      }
    },
    [],
  );

  // Initial fetch on mount. Days changes are handled by the parent passing
  // key={days}, which remounts this component and resets page state.
  useEffect(() => {
    void load(days, 1, INITIAL_SORT.by, INITIAL_SORT.order);
  }, [days, load]);

  const goToPage = useCallback(
    (p: number) => {
      setPage(p);
      void load(days, p, sortBy, sortOrder);
    },
    [days, load, sortBy, sortOrder],
  );

  const handleSortChange = useCallback(
    (columnId: string, dir: 'asc' | 'desc') => {
      const by = SORT_KEY[columnId] ?? 'cost';
      setSortBy(by);
      setSortOrder(dir);
      setPage(1);
      void load(days, 1, by, dir);
    },
    [days, load],
  );

  const totalPages = data ? Math.ceil(data.total / data.limit) : 0;

  return { data, loading, error, page, goToPage, totalPages, handleSortChange };
}

// ── Helpers ───────────────────────────────────────────────────────────────────

function errorStatus(rate: number): 'error' | 'degraded' | 'healthy' {
  return rate > 0.1 ? 'error' : rate > 0.02 ? 'degraded' : 'healthy';
}

function fmtErrorRate(rate: number): string {
  return `${(rate * 100).toFixed(1)}%`;
}

/** What a row is called: the person's name or email, an agent's name, else the principal id. */
function displayName(row: PrincipalUsageRow): string {
  return (
    row.display_name ||
    row.email ||
    (row.principal_type === 'AGENT' ? agentNameFromPrincipalId(row.principal_id) : undefined) ||
    row.principal_id
  );
}

const TYPE_LABELS: Record<string, string> = { AGENT: 'Agent', HUMAN: 'User' };

function TypeBadge({ row }: { row: PrincipalUsageRow }) {
  const label = TYPE_LABELS[row.principal_type];
  return label === undefined ? null : <Badge variant="outline">{label}</Badge>;
}

/** A row's part of the period's spend; null when the total is not known. */
function shareOf(row: PrincipalUsageRow, totalSpend: number | null): string | null {
  if (totalSpend === null || totalSpend <= 0) return null;
  const share = row.estimated_cost_usd / totalSpend;
  return share > 0 && share < 0.01 ? '<1%' : `${Math.round(share * 100)}%`;
}

/** When a caller made their last request. A person without one in the period has an empty time. */
function LastActive({ row }: { row: PrincipalUsageRow }) {
  return row.last_active_at === '' ? 'Not in this period' : <LocalTime at={row.last_active_at} />;
}

// The sorts a narrow screen offers in place of clickable column headers.
const SORT_OPTIONS: { column: string; label: string }[] = [
  { column: 'cost', label: 'Spend' },
  { column: 'requests', label: 'Requests' },
  { column: 'totalTokens', label: 'Tokens' },
  { column: 'errorRate', label: 'Errors' },
  { column: 'latency', label: 'Latency' },
  { column: 'lastActive', label: 'Last active' },
];

// ── Columns ───────────────────────────────────────────────────────────────────

function makeColumns(totalSpend: number | null): DataTableColumn<PrincipalUsageRow>[] {
  return [
    {
      id: 'user',
      header: 'Caller',
      gridWidth: 'minmax(0, 2fr)',
      minWidth: '10rem',
      locked: true,
      cell: (row) => {
        const name = displayName(row);
        return (
          <Stack gap="none" minWidth="none">
            <Stack direction="horizontal" align="center" gap="snug" minWidth="none">
              <Text size="supporting" color="foreground" truncate title={name}>
                {name}
              </Text>
              <TypeBadge row={row} />
            </Stack>
            {name !== row.principal_id && (
              <Text size="caption" color="subtle" mono truncate title={row.principal_id}>
                {row.email ?? row.principal_id}
              </Text>
            )}
          </Stack>
        );
      },
    },
    {
      id: 'requests',
      header: 'Requests',
      gridWidth: '6rem',
      // The one-word header plus its sort icon needs this much; below it the
      // right-aligned header loses its first letter.
      minWidth: '6rem',
      align: 'right',
      sortable: true,
      sortAccessor: (row) => row.request_count,
      cell: (row) => (
        <Text size="supporting" color="muted" mono align="end">
          {fmtNum(row.request_count)}
        </Text>
      ),
    },
    {
      id: 'totalTokens',
      header: 'Tokens',
      gridWidth: '6.5rem',
      minWidth: '4.5rem',
      align: 'right',
      sortable: true,
      sortAccessor: (row) => row.total_tokens,
      cell: (row) => (
        <Text size="supporting" color="muted" mono align="end">
          {fmtNum(row.total_tokens)}
        </Text>
      ),
    },
    {
      id: 'promptTokens',
      header: 'Input tokens',
      gridWidth: '6.5rem',
      minWidth: '4.5rem',
      align: 'right',
      defaultVisible: false,
      sortable: true,
      sortAccessor: (row) => row.prompt_tokens,
      cell: (row) => (
        <Text size="supporting" color="muted" mono align="end">
          {fmtNum(row.prompt_tokens)}
        </Text>
      ),
    },
    {
      id: 'completionTokens',
      header: 'Output tokens',
      gridWidth: '6.5rem',
      minWidth: '4.5rem',
      align: 'right',
      defaultVisible: false,
      sortable: true,
      sortAccessor: (row) => row.completion_tokens,
      cell: (row) => (
        <Text size="supporting" color="muted" mono align="end">
          {fmtNum(row.completion_tokens)}
        </Text>
      ),
    },
    {
      id: 'cacheTokens',
      header: 'Cache tokens',
      gridWidth: '6.5rem',
      minWidth: '4.5rem',
      align: 'right',
      defaultVisible: false,
      cell: (row) => (
        <Stack gap="none" align="end">
          {row.cache_read_tokens > 0 && (
            <Text size="supporting" color="muted" mono align="end">
              {fmtNum(row.cache_read_tokens)} read
            </Text>
          )}
          {row.cache_creation_tokens > 0 && (
            <Text size="supporting" color="muted" mono align="end">
              {fmtNum(row.cache_creation_tokens)} write
            </Text>
          )}
          {row.cache_read_tokens === 0 && row.cache_creation_tokens === 0 && (
            <Text size="supporting" color="subtle" mono align="end">
              —
            </Text>
          )}
        </Stack>
      ),
    },
    {
      id: 'cost',
      header: 'Spend',
      gridWidth: '7rem',
      minWidth: '6rem',
      align: 'right',
      sortable: true,
      sortAccessor: (row) => row.estimated_cost_usd,
      cell: (row) => {
        const share = shareOf(row, totalSpend);
        return (
          <Stack gap="none" align="end">
            <Text size="supporting" color="foreground" mono align="end">
              {fmtSpend(row.estimated_cost_usd)}
            </Text>
            {share !== null && (
              <Text size="caption" color="subtle" mono align="end">
                {share}
              </Text>
            )}
          </Stack>
        );
      },
    },
    {
      id: 'errorRate',
      header: 'Errors',
      gridWidth: '6rem',
      minWidth: '4.5rem',
      align: 'right',
      sortable: true,
      sortAccessor: (row) => row.error_rate,
      cell: (row) => {
        return (
          <Stack align="end" minWidth="none">
            <StatusLabel status={errorStatus(row.error_rate)} mono>
              {fmtErrorRate(row.error_rate)}
            </StatusLabel>
          </Stack>
        );
      },
    },
    {
      id: 'latency',
      header: 'Latency',
      gridWidth: '6.5rem',
      minWidth: '4.5rem',
      align: 'right',
      sortable: true,
      sortAccessor: (row) => row.avg_latency_ms,
      cell: (row) => (
        <Text size="supporting" color="muted" mono align="end">
          {Math.round(row.avg_latency_ms)}ms
        </Text>
      ),
    },
    {
      id: 'lastActive',
      header: 'Last active',
      gridWidth: '8rem',
      minWidth: '6.5rem',
      sortable: true,
      sortAccessor: (row) => new Date(row.last_active_at).getTime(),
      cell: (row) => (
        <Text size="supporting" color="muted" mono={row.last_active_at !== ''}>
          <LastActive row={row} />
        </Text>
      ),
    },
  ];
}

// ── Narrow layout ─────────────────────────────────────────────────────────────

function PrincipalCard({
  row,
  share,
  onOpen,
}: {
  row: PrincipalUsageRow;
  share: string | null;
  onOpen: () => void;
}) {
  const name = displayName(row);
  return (
    <RecordCard
      title={name}
      subtitle={name !== row.principal_id ? (row.email ?? row.principal_id) : undefined}
      trailing={
        <Text size="supporting" weight="emphasis" mono tabular>
          {fmtSpend(row.estimated_cost_usd)}
        </Text>
      }
      fields={[
        ...(TYPE_LABELS[row.principal_type] === undefined
          ? []
          : [{ label: 'Type', value: TYPE_LABELS[row.principal_type] }]),
        ...(share === null ? [] : [{ label: 'Share of spend', value: share }]),
        { label: 'Requests', value: fmtNum(row.request_count) },
        { label: 'Tokens', value: fmtNum(row.total_tokens) },
        {
          label: 'Errors',
          value: (
            <StatusLabel status={errorStatus(row.error_rate)} mono>
              {fmtErrorRate(row.error_rate)}
            </StatusLabel>
          ),
        },
        { label: 'Latency', value: `${Math.round(row.avg_latency_ms)}ms` },
        {
          label: 'Last active',
          value: (
            <Text as="span" size="caption" truncate>
              <LastActive row={row} />
            </Text>
          ),
        },
      ]}
      onClick={onOpen}
      label={`View full usage for ${name}`}
    />
  );
}

function CardsSkeleton() {
  return (
    <Stack gap="snug" role="status" aria-label="Loading callers">
      {Array.from({ length: 3 }).map((_, i) => (
        <Skeleton key={i} shape="block" width="full" size="xl" />
      ))}
    </Stack>
  );
}

function matchesQuery(row: PrincipalUsageRow, q: string): boolean {
  const query = q.toLowerCase();
  return (
    row.principal_id.toLowerCase().includes(query) ||
    (row.email?.toLowerCase().includes(query) ?? false) ||
    (row.display_name?.toLowerCase().includes(query) ?? false)
  );
}

// ── Component ─────────────────────────────────────────────────────────────────

// Parent should pass key={days} so this component remounts when the time
// window changes, resetting page state and triggering a fresh fetch.
export function AnalyticsPrincipalsTable({
  days,
  totalSpend = null,
}: {
  days: AnalyticsDays;
  /** The period's spend over every caller, which each row's share is of; null when not known. */
  totalSpend?: number | null;
}) {
  const router = useRouter();
  const fitsTable = useFitsTable();
  const columns = useMemo(() => makeColumns(totalSpend), [totalSpend]);
  const { data, loading, error, page, goToPage, totalPages, handleSortChange } =
    useAnalyticsPrincipals(days);
  // The sort a narrow screen shows as selected; a desktop sort lives in the table's headers.
  const [sortColumn, setSortColumn] = useState<string>(INITIAL_SORT.column);

  const rows = data?.data ?? [];
  const paged = totalPages > 1;
  // The gateway knows no names, so a search reads the callers on screen.
  const search = {
    searchPlaceholder: paged ? 'Search this page…' : 'Search callers…',
    searchFn: matchesQuery,
    filteredEmptyMessage: paged
      ? 'No caller on this page matches your search.'
      : 'No callers match your search.',
  };

  return (
    <Stack gap="comfortable">
      {error && <StatusNotice tone="error">{error}</StatusNotice>}

      {fitsTable ? (
        <SmartTable
          tableId="analyticsPrincipals"
          data={rows}
          columns={columns}
          getRowKey={(row) => row.principal_id}
          noun="callers"
          {...search}
          defaultSortId="cost"
          defaultSortDir="desc"
          onSortChange={handleSortChange}
          emptyMessage={loading ? 'Loading…' : 'No inference activity in this period.'}
          onRowClick={(row) => router.push(principalUsageHref(row))}
          rowLabel={() => 'View full usage'}
        />
      ) : (
        <RecordList
          data={rows}
          getRowKey={(row) => row.principal_id}
          noun="callers"
          {...search}
          emptyMessage="No inference activity in this period."
          bodyState={loading && rows.length === 0 ? <CardsSkeleton /> : undefined}
          toolbar={
            <Stack direction="horizontal" align="center" gap="snug">
              <Text as="span" size="caption" color="subtle">
                Sort by
              </Text>
              <Stack grow minWidth="none">
                <NativeSelect
                  aria-label="Sort by"
                  value={sortColumn}
                  onChange={(e) => {
                    setSortColumn(e.target.value);
                    handleSortChange(e.target.value, 'desc');
                  }}
                >
                  {SORT_OPTIONS.map((o) => (
                    <option key={o.column} value={o.column}>
                      {o.label}
                    </option>
                  ))}
                </NativeSelect>
              </Stack>
            </Stack>
          }
          renderItem={(row) => (
            <PrincipalCard
              row={row}
              share={shareOf(row, totalSpend)}
              onOpen={() => router.push(principalUsageHref(row))}
            />
          )}
        />
      )}

      {paged && (
        <Stack direction="horizontal" wrap gap="snug" justify="end" align="center">
          <Text size="caption" color="subtle">
            Page {page} of {totalPages}
          </Text>
          <Button
            variant="outline"
            size="sm"
            responsiveSize="lg"
            onClick={() => goToPage(Math.max(1, page - 1))}
            disabled={page <= 1 || loading}
          >
            Previous
          </Button>
          <Button
            variant="outline"
            size="sm"
            responsiveSize="lg"
            onClick={() => goToPage(Math.min(totalPages, page + 1))}
            disabled={page >= totalPages || loading}
          >
            Next
          </Button>
        </Stack>
      )}
    </Stack>
  );
}
