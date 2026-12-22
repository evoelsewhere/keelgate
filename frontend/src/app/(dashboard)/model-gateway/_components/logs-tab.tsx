'use client';

import { useCallback, useMemo, useState } from 'react';
import { useSearchParams } from 'next/navigation';
import {
  Alert,
  Button,
  Callout,
  Icon,
  NativeSelect,
  SegmentedControl,
  Stack,
  Text,
} from '@keelgate/hades';
import { useTimeZone, LocalTime, RecordCard, SmartTable, useIsDesktop } from '@keelgate/components';
import type { DataTableColumn } from '@keelgate/components';
import type { PAT } from '@keelgate/shared/api';
import { useLogsContext } from '../_context/logs-context';
import type { InferenceUsageRecord } from '../_types';
import { fmtDate, fmtCost, fmtTime, fmtNum, isExpired } from '@keelgate/utils';
import { getInferenceStatusVariant, fmtInferenceStatus } from '../_utils';
import { GatewayPageHeader } from './gateway-page-header';
import { InferenceLogDetailModal } from './inference-log-detail-modal';
import { NarrowRecordList } from './narrow-record-list';
import { StatusLabel } from './status-label';
import { useWideLayout } from './use-wide-layout';

// ── Status filter options ─────────────────────────────────────────────────────

const STATUS_OPTIONS: { value: string; label: string }[] = [
  { value: 'success', label: 'Success' },
  { value: 'provider_error', label: 'Provider error' },
  { value: 'policy_denied', label: 'Policy denied' },
  { value: 'auth_error', label: 'Auth error' },
  { value: 'timeout', label: 'Timeout' },
  { value: 'routing_failed', label: 'Routing failed' },
  { value: 'canceled', label: 'Canceled' },
];

// ── Shared cells ──────────────────────────────────────────────────────────────

type DotStatus = 'healthy' | 'degraded' | 'error';

/** The request's outcome as a dot and a name. Policy and auth refusals are amber, faults red. */
function RequestStatus({ record, size }: { record: InferenceUsageRecord; size?: 'caption' }) {
  const variant: DotStatus = getInferenceStatusVariant(record.status);
  return (
    <StatusLabel status={variant} size={size}>
      {fmtInferenceStatus(record.status)}
    </StatusLabel>
  );
}

type KeyStatus = 'active' | 'revoked' | 'expired' | 'unknown';

function keyStatusOf(record: InferenceUsageRecord, patMap: Map<string, PAT>): KeyStatus | null {
  if (!record.token_id) return null;
  const pat = patMap.get(record.token_id);
  if (!pat) return 'unknown';
  if (pat.revoked_at) return 'revoked';
  return isExpired(pat.expires_at) ? 'expired' : 'active';
}

function KeyStatusLabel({ status }: { status: KeyStatus | null }) {
  switch (status) {
    case 'active':
      return <StatusLabel status="healthy">Active</StatusLabel>;
    case 'expired':
      return <StatusLabel status="error">Expired</StatusLabel>;
    case 'revoked':
      return (
        <StatusLabel status="muted" muted>
          Revoked
        </StatusLabel>
      );
    case 'unknown':
      return (
        <StatusLabel status="muted" muted>
          Unknown
        </StatusLabel>
      );
    default:
      return (
        <Text size="caption" color="subtle">
          —
        </Text>
      );
  }
}

const modelOf = (r: InferenceUsageRecord) => r.virtual_model_id ?? r.model_id;

function matchesSearch(row: InferenceUsageRecord, q: string): boolean {
  return (
    row.id.toLowerCase().includes(q) ||
    row.model_id.toLowerCase().includes(q) ||
    (row.virtual_model_id?.toLowerCase().includes(q) ?? false) ||
    (row.error_code?.toLowerCase().includes(q) ?? false)
  );
}

// ── LogsTab ───────────────────────────────────────────────────────────────────

export interface LogsTabProps {
  /** Pre-selected PAT UUID from the URL `?key=` param; passed by the shell. */
  selectedKeyId?: string;
}

export function LogsTab({ selectedKeyId = '' }: LogsTabProps) {
  const { records, hasNextPage, hasPrevPage, pats, error, status, refresh, goNext, goPrev } =
    useLogsContext();
  const timeZone = useTimeZone();
  const isDesktop = useIsDesktop();
  const wide = useWideLayout();
  const buttonSize = isDesktop ? 'sm' : 'lg';

  const searchParams = useSearchParams();

  // Local state so the key filter's `selected` set stays in sync after changes.
  // `replaceState` doesn't trigger Next.js router updates, so we can't derive
  // this from searchParams; we own it here.
  const [activeKeyId, setActiveKeyId] = useState(selectedKeyId);
  const [selectedRecord, setSelectedRecord] = useState<InferenceUsageRecord | null>(null);
  const [outcomeFilter, setOutcomeFilter] = useState<'all' | 'success' | 'error'>('all');

  // Key filter changes update the URL for shareability (deep-links) and call
  // refresh() to re-fetch client-side via the BFF — no RSC navigation, no
  // loading skeleton flash on every dropdown selection.
  const handleKeyChange = useCallback(
    (keyId: string) => {
      const params = new URLSearchParams(searchParams.toString());
      if (keyId) {
        params.set('key', keyId);
      } else {
        params.delete('key');
      }
      window.history.replaceState(null, '', `?${params.toString()}`);
      setActiveKeyId(keyId);
      refresh(keyId || undefined);
    },
    [searchParams, refresh],
  );

  // PAT ID → name lookup for the Key column cell.
  const patNameMap = useMemo(() => {
    const m = new Map<string, string>();
    pats.forEach((p) => m.set(p.id, p.name));
    return m;
  }, [pats]);

  // PAT ID → full PAT record lookup for the Key status column cell.
  const patMap = useMemo(() => new Map(pats.map((p) => [p.id, p])), [pats]);

  const outcomeCounts = useMemo(
    () => ({
      all: records.length,
      success: records.filter((r) => r.status === 'success').length,
      error: records.filter((r) => r.status !== 'success').length,
    }),
    [records],
  );

  const outcomeFilteredRecords = useMemo(() => {
    if (outcomeFilter === 'all') return records;
    if (outcomeFilter === 'success') return records.filter((r) => r.status === 'success');
    return records.filter((r) => r.status !== 'success');
  }, [records, outcomeFilter]);

  const keyOptions = useMemo(
    () =>
      pats.map((p) => ({
        value: p.id,
        label: p.revoked_at ? `${p.name} (Revoked)` : p.name,
      })),
    [pats],
  );

  const columns: DataTableColumn<InferenceUsageRecord>[] = [
    // Request ID — always visible, locked.
    {
      id: 'requestId',
      header: 'Request ID',
      gridWidth: '15rem',
      minWidth: '8.5rem',
      locked: true,
      cell: (row) => (
        <Text size="supporting" color="accent" mono>
          {row.id}
        </Text>
      ),
    },

    // Date — sortable by timestamp; displays date + time stacked.
    {
      id: 'date',
      header: 'Date',
      gridWidth: '8rem',
      minWidth: '6.5rem',
      sortable: true,
      sortAccessor: (row) => new Date(row.created_at).getTime(),
      cell: (row) => (
        <Stack gap="none">
          <Text size="supporting" color="muted" mono>
            <LocalTime at={row.created_at} />
          </Text>
          <Text size="caption" color="subtle" mono>
            <LocalTime at={row.created_at} format={fmtTime} />
          </Text>
        </Stack>
      ),
    },

    // Model — shows the virtual model ID (consumer-facing) with provider as subtitle.
    // Sortable alphabetically by virtual model ID.
    {
      id: 'model',
      header: 'Model',
      gridWidth: 'minmax(0, 1.5fr)',
      minWidth: '7.5rem',
      sortable: true,
      sortAccessor: (row) => modelOf(row),
      cell: (row) => (
        <Stack gap="none">
          <Text size="supporting" mono>
            {modelOf(row)}
          </Text>
          {row.provider && (
            <Text size="caption" color="subtle" mono>
              {row.provider}
            </Text>
          )}
        </Stack>
      ),
    },

    // Provider model — raw provider-side model ID; hidden by default.
    {
      id: 'providerModel',
      header: 'Provider model',
      gridWidth: 'minmax(0, 1.5fr)',
      minWidth: '8rem',
      defaultVisible: false,
      sortable: true,
      sortAccessor: (row) => row.model_id,
      cell: (row) => (
        <Text size="supporting" color="muted" mono>
          {row.model_id}
        </Text>
      ),
    },

    // Status — client-side filter (no navigation required).
    {
      id: 'status',
      header: 'Status',
      gridWidth: '9rem',
      minWidth: '7rem',
      filter: {
        mode: 'client',
        options: STATUS_OPTIONS,
        filterFn: (row, selected) => selected.has(row.status),
      },
      cell: (row) => (
        <Stack gap="tight">
          <RequestStatus record={row} />
          {row.error_code && (
            <Text size="caption" color="muted" mono>
              {row.error_code}
            </Text>
          )}
        </Stack>
      ),
    },

    // Key — server-side filter: selecting a key calls refresh() for a
    // client-side BFF fetch; the URL is updated via replaceState for shareability.
    {
      id: 'key',
      header: 'Key',
      gridWidth: 'minmax(0, 1fr)',
      minWidth: '3.5rem',
      filter: {
        mode: 'server',
        options: keyOptions,
        selected: new Set(activeKeyId ? [activeKeyId] : []),
        // Single-select radio behaviour: clicking the active key deselects it.
        onToggle: (val) => handleKeyChange(val === activeKeyId ? '' : val),
        onClear: () => handleKeyChange(''),
      },
      cell: (row) => {
        const keyName = row.token_id ? (patNameMap.get(row.token_id) ?? 'Unknown key') : '—';
        return (
          <Stack gap="none">
            <Text size="supporting">{keyName}</Text>
            {row.token_id && (
              <Text size="caption" color="subtle" mono>
                {row.token_id}
              </Text>
            )}
          </Stack>
        );
      },
    },

    // Key status — derived from the PAT list; not sortable or filterable.
    {
      id: 'keyStatus',
      header: 'Key status',
      gridWidth: '7rem',
      minWidth: '5.5rem',
      cell: (row) => <KeyStatusLabel status={keyStatusOf(row, patMap)} />,
    },

    // Latency — right-aligned, sortable.
    {
      id: 'latency',
      header: 'Latency',
      gridWidth: '6rem',
      minWidth: '4.5rem',
      align: 'right',
      sortable: true,
      sortAccessor: (row) => row.latency_ms,
      cell: (row) => (
        <Text size="supporting" color="muted" mono tabular align="end">
          {row.latency_ms}ms
        </Text>
      ),
    },

    // Tokens — right-aligned, sortable by effective total (including cache).
    {
      id: 'tokens',
      header: 'Tokens',
      gridWidth: '7rem',
      minWidth: '4.5rem',
      align: 'right',
      sortable: true,
      sortAccessor: (row) => row.total_tokens,
      cell: (row) => (
        <Stack gap="none" align="end">
          <Text size="supporting" color="muted" mono tabular align="end">
            {fmtNum(row.prompt_tokens)} in
          </Text>
          <Text size="supporting" color="muted" mono tabular align="end">
            {fmtNum(row.completion_tokens)} out
          </Text>
          {row.cache_read_input_tokens > 0 && (
            <Text size="caption" color="subtle" mono tabular align="end">
              +{fmtNum(row.cache_read_input_tokens)} cached
            </Text>
          )}
          {row.cache_creation_input_tokens > 0 && (
            <Text size="caption" color="subtle" mono tabular align="end">
              +{fmtNum(row.cache_creation_input_tokens)} written
            </Text>
          )}
        </Stack>
      ),
    },

    // Cost — right-aligned, sortable.
    {
      id: 'cost',
      header: 'Cost',
      gridWidth: '6rem',
      minWidth: '4.5rem',
      align: 'right',
      sortable: true,
      sortAccessor: (row) => row.estimated_cost_usd ?? 0,
      cell: (row) => (
        <Text size="supporting" mono tabular align="end">
          {fmtCost(row.estimated_cost_usd)}
        </Text>
      ),
    },
  ];

  const deletedKeySelected = !!activeKeyId && status !== 'loading' && !patMap.has(activeKeyId);

  const outcomeFilterControl = (
    <SegmentedControl
      aria-label="Filter logs by outcome"
      value={outcomeFilter}
      onChange={(v) => setOutcomeFilter(v as typeof outcomeFilter)}
      options={[
        { value: 'all', label: 'All', count: outcomeCounts.all },
        { value: 'success', label: 'Success', count: outcomeCounts.success },
        { value: 'error', label: 'Error', count: outcomeCounts.error },
      ]}
    />
  );

  // The table filters by key from its Key column. Cards have no columns, so they get a select.
  const narrowFilters = (
    <Stack gap="snug">
      {outcomeFilterControl}
      <NativeSelect
        aria-label="Filter logs by API key"
        value={activeKeyId}
        onChange={(e) => handleKeyChange(e.target.value)}
      >
        <option value="">All keys</option>
        {keyOptions.map((o) => (
          <option key={o.value} value={o.value}>
            {o.label}
          </option>
        ))}
      </NativeSelect>
    </Stack>
  );

  return (
    <Stack gap="comfortable">
      <GatewayPageHeader
        title="Inference logs"
        description="Every request that went through the gateway. Open one for its tokens, cost and routing."
        actions={
          <Button
            variant="outline"
            size={buttonSize}
            onClick={() => refresh(activeKeyId || undefined)}
            disabled={status === 'loading'}
          >
            <Icon name="refresh-cw" size="2xs" />
            {status === 'loading' ? 'Refreshing…' : 'Refresh'}
          </Button>
        }
      />

      {error && (
        <Alert variant="error">
          <Icon name="alert-circle" size="2xs" color="status-error" />
          <Text size="caption" color="muted">
            {error}
          </Text>
        </Alert>
      )}

      {deletedKeySelected && (
        <Callout variant="warning">
          <Text size="caption">
            The selected API key was not found. It may have been deleted or expired. Logs are still
            filtered to that key. Clear the key filter to see all logs.
          </Text>
        </Callout>
      )}

      {wide ? (
        <SmartTable
          tableId="inferenceLogs"
          data={outcomeFilteredRecords}
          columns={columns}
          getRowKey={(row) => row.id}
          noun="requests"
          searchPlaceholder="Search request ID or model…"
          searchFn={matchesSearch}
          defaultSortId="date"
          defaultSortDir="desc"
          emptyMessage="No inference requests yet."
          filteredEmptyMessage="No logs match your filters."
          onRowClick={setSelectedRecord}
          rowLabel={(row) => `View request ${row.id}`}
          quickFilters={outcomeFilterControl}
        />
      ) : (
        <NarrowRecordList
          items={outcomeFilteredRecords}
          getKey={(row) => row.id}
          noun="requests"
          searchPlaceholder="Search request ID or model…"
          searchFn={matchesSearch}
          quickFilters={narrowFilters}
          emptyMessage="No inference requests yet."
          filteredEmptyMessage="No logs match your filters."
          renderCard={(row) => (
            <RecordCard
              title={modelOf(row)}
              mono
              subtitle={`${fmtDate(row.created_at, timeZone)} ${fmtTime(row.created_at, timeZone)} · ${row.id}`}
              label={`View request ${row.id}`}
              onClick={() => setSelectedRecord(row)}
              trailing={<RequestStatus record={row} size="caption" />}
              fields={[
                { label: 'Latency', value: `${row.latency_ms}ms` },
                { label: 'Tokens', value: fmtNum(row.total_tokens) },
                { label: 'Cost', value: fmtCost(row.estimated_cost_usd) },
                ...(row.token_id
                  ? [{ label: 'Key', value: patNameMap.get(row.token_id) ?? 'Unknown key' }]
                  : []),
              ]}
            />
          )}
        />
      )}

      {(hasPrevPage || hasNextPage) && (
        <Stack direction="horizontal" gap="snug" justify="end">
          <Button variant="outline" size={buttonSize} onClick={goPrev} disabled={!hasPrevPage}>
            Previous
          </Button>
          <Button variant="outline" size={buttonSize} onClick={goNext} disabled={!hasNextPage}>
            Next
          </Button>
        </Stack>
      )}

      <InferenceLogDetailModal
        record={selectedRecord}
        keyName={selectedRecord?.token_id ? patNameMap.get(selectedRecord.token_id) : undefined}
        onClose={() => setSelectedRecord(null)}
      />
    </Stack>
  );
}
