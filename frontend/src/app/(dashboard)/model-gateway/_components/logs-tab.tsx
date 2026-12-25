'use client';

/** @tier 3 — logs-scoped. The request log: one line per request, the rest one press away. */
import { useCallback, useMemo, useState } from 'react';
import Link from 'next/link';
import { useSearchParams } from 'next/navigation';
import {
  Alert,
  Anchor,
  Button,
  Callout,
  EmptyState,
  Icon,
  NativeSelect,
  SegmentedControl,
  Stack,
  Text,
} from '@keelgate/hades';
import {
  PageHeader,
  RecordCard,
  RecordList,
  ScrollRow,
  SmartTable,
  useFitsTable,
  useIsWide,
  useNow,
  useTimeZone,
} from '@keelgate/components';
import type { DataTableColumn } from '@keelgate/components';
import type { PAT } from '@keelgate/shared/api';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { fmtCost, fmtNum } from '@keelgate/utils';
import { keyStatus } from '../keys/_components/key-words';
import { useLogsContext } from '../_context/logs-context';
import type { InferenceUsageRecord } from '../_types';
import { getInferenceStatusVariant } from '../_utils';
import { InferenceLogDetailModal } from './inference-log-detail-modal';
import {
  chosenResults,
  clockTime,
  dayUnlessToday,
  durationWords,
  FAILED,
  RESULT_OPTIONS,
  resultFilter,
  resultWords,
  tokenSplit,
} from './log-words';
import { StatusLabel } from './status-label';

const modelOf = (r: InferenceUsageRecord) => r.virtual_model_id ?? r.model_id;

function matchesSearch(row: InferenceUsageRecord, q: string): boolean {
  return (
    row.id.toLowerCase().includes(q) ||
    row.model_id.toLowerCase().includes(q) ||
    (row.virtual_model_id?.toLowerCase().includes(q) ?? false) ||
    (row.error_code?.toLowerCase().includes(q) ?? false)
  );
}

/** The result as a dot and a word; the error code is in the tooltip and in the dialog. */
function Result({ record, size }: { record: InferenceUsageRecord; size?: 'caption' }) {
  return (
    <Stack minWidth="none" title={record.error_code ?? undefined}>
      <StatusLabel status={getInferenceStatusVariant(record.status)} size={size}>
        {resultWords(record.status)}
      </StatusLabel>
    </Stack>
  );
}

function Figure({ children, title }: { children: string; title?: string }) {
  return (
    <Text size="supporting" color="muted" mono tabular align="end" title={title}>
      {children}
    </Text>
  );
}

/** An agent, for the filter and the column. */
export interface NamedAgent {
  slug: string;
  name: string;
}

/** A column of figures: right-aligned and sortable. */
function figures(
  id: string,
  header: string,
  gridWidth: string,
  value: (row: InferenceUsageRecord) => number,
  write: (row: InferenceUsageRecord) => string,
  more: Partial<DataTableColumn<InferenceUsageRecord>> & {
    title?: (row: InferenceUsageRecord) => string;
  } = {},
): DataTableColumn<InferenceUsageRecord> {
  const { title, ...column } = more;
  return {
    id,
    header,
    gridWidth,
    minWidth: gridWidth,
    align: 'right',
    sortable: true,
    sortAccessor: value,
    cell: (row) => <Figure title={title?.(row)}>{write(row)}</Figure>,
    ...column,
  };
}

export interface LogsTabProps {
  /** Pre-selected PAT UUID from the URL `?key=` param; passed by the shell. */
  selectedKeyId?: string;
  /** Pre-selected agent slug from the URL `?agent=` param. */
  selectedAgent?: string;
  /** Pre-selected results from the URL `?status=` param, as `resultFilter` writes them. */
  selectedStatus?: string;
  /** The tenant's agents. Empty when the person may not read them; the slugs stand in. */
  agents?: NamedAgent[];
}

const NO_AGENTS: NamedAgent[] = [];

export function LogsTab({
  selectedKeyId = '',
  selectedAgent = '',
  selectedStatus = '',
  agents = NO_AGENTS,
}: LogsTabProps) {
  const { records, hasNextPage, hasPrevPage, scope, pats, error, status, refresh, goNext, goPrev } =
    useLogsContext();
  const ofTenant = scope === 'tenant';
  const fitsTable = useFitsTable();
  const wide = useIsWide();
  const timeZone = useTimeZone();
  const now = useNow();
  const searchParams = useSearchParams();

  // Local state so the selects stay in step after a change: `replaceState` does not update the
  // router, so it cannot be read back from `searchParams`.
  const [activeKeyId, setActiveKeyId] = useState(selectedKeyId);
  const [activeAgent, setActiveAgent] = useState(selectedAgent);
  const [activeStatus, setActiveStatus] = useState(selectedStatus);
  const [selected, setSelected] = useState<InferenceUsageRecord | null>(null);

  const reload = () =>
    void refresh({
      key: activeKeyId || undefined,
      agent: activeAgent || undefined,
      status: activeStatus || undefined,
    });

  // The address is updated for sharing, and the records are fetched from the client, so choosing a
  // filter does not flash the loading screen.
  const choose = useCallback(
    (key: string, agent: string, status: string) => {
      const params = new URLSearchParams(searchParams.toString());
      for (const [name, value] of [
        ['key', key],
        ['agent', agent],
        ['status', status],
      ] as const) {
        if (value) params.set(name, value);
        else params.delete(name);
      }
      window.history.replaceState(null, '', `?${params.toString()}`);
      setActiveKeyId(key);
      setActiveAgent(agent);
      setActiveStatus(status);
      void refresh({
        key: key || undefined,
        agent: agent || undefined,
        status: status || undefined,
      });
    },
    [searchParams, refresh],
  );

  const patById = useMemo(() => new Map<string, PAT>(pats.map((p) => [p.id, p])), [pats]);
  // The person's own keys are all that is known by name.
  const unknownKey = ofTenant ? 'Another caller’s key' : 'Unknown key';
  const keyName = (r: InferenceUsageRecord) =>
    r.token_id ? (patById.get(r.token_id)?.name ?? unknownKey) : 'None';
  const agentNames = useMemo(() => new Map(agents.map((a) => [a.slug, a.name])), [agents]);
  const agentName = (slug: string) => agentNames.get(slug) ?? slug;
  // An agent deleted since is no longer in the list, and is found by its requests.
  const agentSlugs = [
    ...new Set([
      ...agentNames.keys(),
      ...records.flatMap((r) => r.agent_slug ?? []),
      ...(activeAgent ? [activeAgent] : []),
    ]),
  ].sort((a, b) => agentName(a).localeCompare(agentName(b)));
  const keyState = (r: InferenceUsageRecord) => {
    const pat = r.token_id ? patById.get(r.token_id) : undefined;
    if (!pat) return r.token_id ? 'Unknown' : 'None';
    return keyStatus(pat, now).label;
  };

  const chooseStatus = (status: string) => choose(activeKeyId, activeAgent, status);
  const results = chosenResults(activeStatus);
  // One failure chosen in the header is a part of "Failed"; success with a failure is no segment.
  const segment =
    results.size === 0
      ? ''
      : activeStatus === 'success'
        ? 'success'
        : results.has('success')
          ? 'mixed'
          : FAILED;

  const day = (r: InferenceUsageRecord) => dayUnlessToday(r.created_at, now, timeZone);

  const columns: DataTableColumn<InferenceUsageRecord>[] = [
    {
      id: 'time',
      header: 'Time',
      gridWidth: '6rem',
      minWidth: '6rem',
      locked: true,
      sortable: true,
      sortAccessor: (r) => Date.parse(r.created_at),
      cell: (r) => (
        <Stack gap="none">
          <Text size="supporting" color="muted" mono tabular>
            {clockTime(r.created_at, timeZone)}
          </Text>
          {day(r) !== null && (
            <Text size="caption" color="subtle">
              {day(r)}
            </Text>
          )}
        </Stack>
      ),
    },
    {
      id: 'result',
      header: 'Result',
      gridWidth: '8rem',
      minWidth: '8rem',
      filter: {
        mode: 'server',
        options: RESULT_OPTIONS,
        selected: results,
        onToggle: (status) => {
          const next = new Set(results);
          if (!next.delete(status)) next.add(status);
          chooseStatus(resultFilter(next));
        },
        onClear: () => chooseStatus(''),
      },
      cell: (r) => <Result record={r} />,
    },
    {
      id: 'model',
      header: 'Model',
      gridWidth: 'minmax(0, 1.5fr)',
      minWidth: '14rem',
      sortable: true,
      sortAccessor: modelOf,
      cell: (r) => (
        <Stack gap="none" minWidth="none">
          <Text size="caption" mono truncate title={modelOf(r)}>
            {modelOf(r)}
          </Text>
          {r.provider && (
            <Text size="caption" color="subtle" truncate>
              {r.provider}
            </Text>
          )}
        </Stack>
      ),
    },
    ...(ofTenant
      ? [
          {
            id: 'agent',
            header: 'Agent',
            gridWidth: 'minmax(0, 1fr)',
            minWidth: '9rem',
            sortable: true,
            sortAccessor: (r: InferenceUsageRecord) => agentName(r.agent_slug ?? ''),
            cell: (r: InferenceUsageRecord) => (
              <Text
                size="supporting"
                color={r.agent_slug ? 'foreground' : 'subtle'}
                truncate
                title={r.agent_slug}
              >
                {r.agent_slug ? agentName(r.agent_slug) : 'None'}
              </Text>
            ),
          },
        ]
      : []),
    {
      id: 'providerModel',
      header: 'Provider model',
      gridWidth: 'minmax(0, 1.5fr)',
      minWidth: '13rem',
      defaultVisible: false,
      sortable: true,
      sortAccessor: (r) => r.model_id,
      cell: (r) => (
        <Text size="supporting" color="muted" mono truncate title={r.model_id}>
          {r.model_id}
        </Text>
      ),
    },
    {
      id: 'requestId',
      header: 'Request id',
      gridWidth: '13rem',
      minWidth: '13rem',
      defaultVisible: false,
      cell: (r) => (
        <Text size="supporting" color="muted" mono truncate title={r.id}>
          {r.id}
        </Text>
      ),
    },
    {
      id: 'key',
      header: 'Key',
      gridWidth: '12.25rem',
      minWidth: '12.25rem',
      sortable: true,
      sortAccessor: keyName,
      // Beside the agent it takes the room of the latency and the cost at 1280 pixels.
      defaultVisible: !ofTenant,
      cell: (r) => (
        <Text
          size="supporting"
          color={r.token_id ? 'foreground' : 'subtle'}
          truncate
          title={keyName(r)}
        >
          {keyName(r)}
        </Text>
      ),
    },
    {
      id: 'keyStatus',
      header: 'Key status',
      gridWidth: '9rem',
      minWidth: '9rem',
      defaultVisible: false,
      cell: (r) => (
        <Text size="supporting" color="muted">
          {keyState(r)}
        </Text>
      ),
    },
    figures(
      'tokens',
      'Tokens',
      '5.25rem',
      (r) => r.total_tokens,
      (r) => fmtNum(r.total_tokens),
      {
        title: tokenSplit,
      },
    ),
    figures(
      'input',
      'Input',
      '6rem',
      (r) => r.prompt_tokens,
      (r) => fmtNum(r.prompt_tokens),
      {
        defaultVisible: false,
      },
    ),
    figures(
      'output',
      'Output',
      '6rem',
      (r) => r.completion_tokens,
      (r) => fmtNum(r.completion_tokens),
      { defaultVisible: false },
    ),
    figures(
      'cache',
      'Cache',
      '6rem',
      (r) => r.cache_read_input_tokens,
      (r) => fmtNum(r.cache_read_input_tokens),
      {
        defaultVisible: false,
        title: (r) =>
          `${fmtNum(r.cache_read_input_tokens)} read, ${fmtNum(r.cache_creation_input_tokens)} written`,
      },
    ),
    figures(
      'latency',
      'Latency',
      '4.5rem',
      (r) => r.latency_ms,
      (r) => durationWords(r.latency_ms),
    ),
    figures(
      'cost',
      'Cost',
      '4.5rem',
      (r) => r.estimated_cost_usd ?? 0,
      (r) => fmtCost(r.estimated_cost_usd),
    ),
  ];

  const loading = status === 'loading';
  const keyGone = !!activeKeyId && !loading && !patById.has(activeKeyId);
  const narrowed = activeKeyId !== '' || activeAgent !== '';
  const filtered = narrowed || activeStatus !== '';
  const clearFilters = () => {
    if (filtered) choose('', '', '');
  };

  const filters = (
    <Stack direction="horizontal" align="center" gap="snug" wrap minWidth="none">
      <ScrollRow>
        <SegmentedControl
          aria-label="Filter logs by result"
          value={segment}
          onChange={chooseStatus}
          options={[
            { value: '', label: 'All' },
            { value: 'success', label: 'Succeeded' },
            { value: FAILED, label: 'Failed' },
          ]}
        />
      </ScrollRow>
      {ofTenant && (
        <Stack style={{ width: fitsTable ? '12rem' : '100%' }}>
          <NativeSelect
            aria-label="Filter logs by agent"
            value={activeAgent}
            onChange={(e) => choose(activeKeyId, e.target.value, activeStatus)}
          >
            <option value="">All agents and people</option>
            {agentSlugs.map((slug) => (
              <option key={slug} value={slug}>
                {agentName(slug)}
              </option>
            ))}
          </NativeSelect>
        </Stack>
      )}
      <Stack style={{ width: fitsTable ? '14rem' : '100%' }}>
        <NativeSelect
          aria-label="Filter logs by API key"
          value={activeKeyId}
          onChange={(e) => choose(e.target.value, activeAgent, activeStatus)}
        >
          <option value="">All keys</option>
          {pats.map((p) => (
            <option key={p.id} value={p.id}>
              {p.revoked_at ? `${p.name} (revoked)` : p.name}
            </option>
          ))}
          {keyGone && <option value={activeKeyId}>Unknown key</option>}
        </NativeSelect>
      </Stack>
      {narrowed && (
        <Button variant="ghost" size="sm" onClick={clearFilters}>
          Clear filters
        </Button>
      )}
    </Stack>
  );

  // In place of the rows: the load failed and there is nothing to keep, or nothing was ever sent.
  const nothing =
    records.length > 0 ? undefined : error ? (
      <Stack role="alert">
        <EmptyState
          bare
          icon="triangle-alert"
          title="Logs did not load"
          description={error}
          action={
            <Button variant="outline" onClick={reload}>
              Try again
            </Button>
          }
        />
      </Stack>
    ) : !filtered ? (
      <Stack gap="snug" align="center">
        <EmptyState
          bare
          icon="scroll-text"
          title="No requests yet"
          description="Requests show here once a tool or a script calls the gateway."
        />
        <Anchor asChild>
          <Link href={APP_ROUTES.modelGateway.setup}>How to set up a tool</Link>
        </Anchor>
      </Stack>
    ) : undefined;

  const shared = {
    noun: 'requests',
    // The gateway has no text search: this one reads the loaded page.
    searchPlaceholder: 'Search this page…',
    searchFn: matchesSearch,
    filtered,
    onClearFilters: clearFilters,
    emptyMessage: 'No requests yet',
    filteredEmptyMessage:
      records.length > 0 ? 'No request on this page matches' : 'No requests match',
    bodyState: nothing,
  };

  return (
    <Stack gap="comfortable">
      <PageHeader
        title="Inference logs"
        description={`${
          ofTenant
            ? 'Every request of the tenant that went through the gateway.'
            : 'Your own requests through the gateway, and those of agents that acted for you.'
        } Open one for its tokens, cost and routing.`}
        actions={
          <Button
            variant="outline"
            {...(wide && { size: 'icon' as const, 'aria-label': 'Refresh', title: 'Refresh' })}
            onClick={reload}
            disabled={loading}
          >
            <Icon name="refresh-cw" size="2xs" spin={loading} label="" />
            {!wide && 'Refresh'}
          </Button>
        }
      />

      {error && records.length > 0 && (
        <Alert variant="error">
          <Text size="supporting">Logs did not load. {error}</Text>
        </Alert>
      )}
      {keyGone && (
        <Callout variant="warning">
          <Text size="caption">
            The selected API key was not found. It may have been deleted. Logs are still filtered to
            it.
          </Text>
        </Callout>
      )}

      {fitsTable ? (
        <SmartTable
          {...shared}
          tableId="inferenceLogs"
          data={records}
          columns={columns}
          getRowKey={(r) => r.id}
          defaultSortId="time"
          defaultSortDir="desc"
          onRowClick={setSelected}
          rowLabel={(r) => `View request ${r.id}`}
          quickFilters={filters}
        />
      ) : (
        <RecordList
          {...shared}
          data={records}
          getRowKey={(r) => r.id}
          toolbar={filters}
          showCount={!hasPrevPage && !hasNextPage}
          renderItem={(r) => (
            <RecordCard
              title={modelOf(r)}
              mono
              subtitle={
                <Stack gap="tight" minWidth="none">
                  <Result record={r} size="caption" />
                  <Text size="caption" color="muted">
                    {[
                      day(r) ?? clockTime(r.created_at, timeZone),
                      ofTenant && r.agent_slug ? agentName(r.agent_slug) : null,
                      r.token_id ? keyName(r) : null,
                      `${fmtNum(r.total_tokens)} tokens`,
                      durationWords(r.latency_ms),
                      fmtCost(r.estimated_cost_usd),
                    ]
                      .filter(Boolean)
                      .join(', ')}
                  </Text>
                </Stack>
              }
              label={`View request ${r.id}`}
              onClick={() => setSelected(r)}
            />
          )}
        />
      )}

      {(hasPrevPage || hasNextPage) && (
        <Stack direction="horizontal" gap="snug" justify="end">
          <Button variant="outline" onClick={() => void goPrev()} disabled={!hasPrevPage}>
            Previous
          </Button>
          <Button variant="outline" onClick={() => void goNext()} disabled={!hasNextPage}>
            Next
          </Button>
        </Stack>
      )}

      <InferenceLogDetailModal
        record={selected}
        keyName={selected ? keyName(selected) : undefined}
        onClose={() => setSelected(null)}
      />
    </Stack>
  );
}
