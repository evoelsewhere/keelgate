'use client';

/**
 * @tier 3 — triggers-scoped. One trigger's delivery history as a table, newest first: quick
 * filters and search in the toolbar, each row opening in place onto its payload and outcome.
 * The rows scroll inside the table, so a long history does not lengthen the modal.
 */

import { useMemo, useState } from 'react';
import {
  Button,
  DataTable,
  EmptyState,
  NativeSelect,
  SectionLabel,
  SegmentedControl,
  Skeleton,
  Stack,
  StatusDot,
  Text,
} from '@keelgate/hades';
import type { DataTableColumn } from '@keelgate/hades';
import { deliveryDotStatus, deliveryFrom, dispatchDuration } from '../_types';
import { RunLink } from './run-link';
import { DeliveryFrom } from './delivery-from';
import type { DeliveryRow } from '../_types';
import { rangeSuffix } from '../_types/stats';
import type { StatsRange, TriggerStatsRow } from '../_types/stats';
import { RecordCard, TimeAgo, useIsDesktop } from '@keelgate/components';
import { DeliveryDetail } from './delivery-detail';
import { RecordCardView } from './record-card-view';
import { StatusChip } from './status-chip';
import { NextPageError } from './next-page-error';
import { deliveryResult, deliveryStatusLabel } from '../_types/delivery-words';
import type { DeliveryResult } from '../_types/delivery-words';
import type { DeliveryRunRow } from '../_types';
import type { RedeliverAction } from './delivery-detail';
import type { RoutingAgentName } from './delivery-routing';

/**
 * The quick filters: `all`, or the trigger status the API filters this trigger's deliveries on.
 * Each outcome counts under one, and the counts sum to All.
 */
export const TRIGGER_STATUS_OPTIONS = [
  { value: 'all', label: 'All' },
  { value: 'started', label: 'Started' },
  { value: 'failed', label: 'Failed' },
  { value: 'filtered', label: 'Filtered' },
  { value: 'skipped', label: 'Skipped' },
  { value: 'superseded', label: 'Superseded' },
  { value: 'missed', label: 'Missed' },
  { value: 'verified', label: 'Verified' },
] as const;

export type DeliveryFilter = (typeof TRIGGER_STATUS_OPTIONS)[number]['value'];

/** The outcomes that are failures of this trigger. */
export const FAILED_OUTCOMES = new Set(['failed', 'denied', 'dropped']);

/** What an outcome of one trigger means, where the delivery as a whole has no word for it. */
const OUTCOME_REASONS: Record<string, string> = {
  filtered: 'Filtered out',
  superseded: 'Replaced by a newer event',
  dropped: 'Dropped at the limit',
  denied: 'Denied by policy',
  unrouted: 'No agent was chosen',
  paused: 'The trigger was paused',
  cancelled: 'The trigger was deleted',
  joined: 'Joined a run',
  sent: 'Message sent',
  repeated: 'Already said within the hour',
  no_work: 'Checked, no work',
  alert_over: 'The alert was over',
};

/** This trigger's row in a delivery's fan-out, if it has one. */
export function outcomeOf(d: DeliveryRow, triggerId: string): DeliveryRunRow | undefined {
  return d.runs.find((r) => r.triggerId === triggerId);
}

/** What came of a delivery for one trigger, in the words the Deliveries tab uses. */
export function outcomeResult(d: DeliveryRow, outcome: DeliveryRunRow | undefined): DeliveryResult {
  const scoped: DeliveryRow = {
    ...d,
    runs: [],
    ...(outcome !== undefined && {
      status: outcome.status,
      runId: outcome.runId,
      error: outcome.error,
    }),
  };
  const result = deliveryResult(scoped);
  if (result.runId !== undefined || result.title !== undefined) return result;
  return { text: OUTCOME_REASONS[scoped.status] ?? result.text };
}

/** How the range reads in the list's text. All history has no counts. */
function rangeText(range: StatsRange): { suffix: string; caption: string | null; aria: string } {
  if (range === 'all') return { suffix: '', caption: null, aria: 'Filter deliveries by outcome' };
  return {
    suffix: rangeSuffix(range),
    caption: `Last ${range}`,
    aria: `Filter deliveries by outcome, with counts for the last ${range}`,
  };
}

/** The outcomes a filter is always offered for; the others only when something had them. */
const STANDING_FILTERS = new Set<DeliveryFilter>(['all', 'started', 'failed']);

/** The filters on offer, with their counts where the range has them. */
function filterOptions(range: StatsRange, stats: TriggerStatsRow, selected: DeliveryFilter) {
  if (range === 'all') return [...TRIGGER_STATUS_OPTIONS];
  return TRIGGER_STATUS_OPTIONS.map((f) => ({
    ...f,
    count: f.value === 'all' ? stats.deliveries : (stats.statusCounts[f.value] ?? 0),
  })).filter((f) => f.count > 0 || f.value === selected || STANDING_FILTERS.has(f.value));
}

/** How tall the table grows before its rows scroll inside it. */
const TABLE_MAX_HEIGHT = '26rem';

interface DeliveryListProps {
  /** Deliveries that reached this trigger and pass the filter, newest first. */
  deliveries: DeliveryRow[];
  filter: DeliveryFilter;
  onFilterChange: (filter: DeliveryFilter) => void;
  /** The trigger's stats over the range, which the filter counts show. */
  stats: TriggerStatsRow;
  /** The range the counts and the list cover. All history shows no counts. */
  window: StatsRange;
  /** The first page has not landed: a placeholder shows in place of the table. */
  loading?: boolean;
  /** There are older deliveries in the range; the pager fetches them. */
  hasMore?: boolean;
  /** An older page is on its way. */
  loadingMore?: boolean;
  /** Why the last fetch failed, if it did. */
  error?: string | null;
  onLoadOlder?: () => void;
  onRetry?: () => void;
  /** The trigger whose outcome to read out of each delivery's fan-out. */
  triggerId: string;
  /** Which delivery's payload is open, if any. */
  expandedId: string | null;
  onToggleExpanded: (id: string | null) => void;
  /** Replays a delivery. */
  onRedeliver?: RedeliverAction;
  /** False when the caller may not replay; Redeliver shows disabled with the reason. */
  redeliverAllowed?: boolean;
  /** Names the agents a routing decision mentions. */
  agents?: RoutingAgentName[];
  /** Where a run id links to. Omit when the run's agent is not known. */
  runHref?: (runId: string) => string;
  /** What the empty state says deliveries come from, e.g. `github-example-org`. */
  sourceName?: string;
  /** The event the trigger listens for, for the empty state's sentence. */
  eventType?: string;
}

/** A delivery with what each cell reads, worked out once. */
interface DeliveryTableRow {
  d: DeliveryRow;
  status: string;
  label: string;
  result: DeliveryResult;
  tone: ReturnType<typeof deliveryDotStatus>;
  duration: string;
}

/** Compact relative time, so a column of these stays scannable. */
function shortAgo(iso: string, now: number): string {
  const ms = now - Date.parse(iso);
  if (!Number.isFinite(ms)) return '—';
  const mins = Math.floor(ms / 60000);
  if (mins < 1) return 'now';
  if (mins < 60) return `${mins}m`;
  const hours = Math.floor(mins / 60);
  return hours < 24 ? `${hours}h` : `${Math.floor(hours / 24)}d`;
}

/** What the empty state says deliveries come from. */
function emptyDescription(sourceName?: string, eventType?: string): string {
  return sourceName !== undefined && eventType !== undefined && eventType !== ''
    ? `Deliveries appear here when ${sourceName} sends ${eventType}.`
    : 'Deliveries appear here the moment this trigger fires.';
}

/** What came of a delivery; its run is a link where the run's agent is known. */
function ResultText({
  result,
  runHref,
}: {
  result: DeliveryResult;
  runHref: DeliveryListProps['runHref'];
}) {
  const href = result.runId === undefined ? undefined : runHref?.(result.runId);
  return (
    <Text
      as="span"
      size="supporting"
      color="muted"
      truncate={href === undefined}
      {...(href !== undefined && { style: { display: 'block' } })}
      title={result.title ?? result.text}
    >
      {href === undefined ? result.text : <RunLink href={href}>{result.text}</RunLink>}
    </Text>
  );
}

export function DeliveryList({
  deliveries,
  filter,
  onFilterChange,
  stats,
  window: range,
  loading = false,
  hasMore = false,
  loadingMore,
  error = null,
  onLoadOlder,
  onRetry,
  triggerId,
  expandedId,
  onToggleExpanded,
  onRedeliver,
  redeliverAllowed = true,
  agents,
  runHref,
  sourceName,
  eventType,
}: DeliveryListProps) {
  // The delivery's own status is the arrival-level verdict; this trigger's row
  // in the fan-out is the one that answers "and what happened for me". Prefer
  // the latter and fall back to the former.
  const rows = useMemo<DeliveryTableRow[]>(
    () =>
      deliveries.map((d) => {
        const outcome = outcomeOf(d, triggerId);
        const status = outcome?.status ?? d.status;
        return {
          d,
          status,
          label: deliveryStatusLabel(status),
          result: outcomeResult(d, outcome),
          tone: deliveryDotStatus(status),
          duration: dispatchDuration(d.receivedAt, outcome?.createdAt ?? null),
        };
      }),
    [deliveries, triggerId],
  );
  const isDesktop = useIsDesktop();
  const text = rangeText(range);
  const options = filterOptions(range, stats, filter);
  // Once an outcome has been chosen the filters stay on screen whatever comes back, so that
  // the one in use keeps the focus.
  const [hasFiltered, setHasFiltered] = useState(filter !== 'all');
  if (filter !== 'all' && !hasFiltered) setHasFiltered(true);

  const columns = useMemo<DataTableColumn<DeliveryTableRow>[]>(
    () => [
      {
        id: 'status',
        header: 'Status',
        gridWidth: '7rem',
        minWidth: '6rem',
        locked: true,
        cell: ({ tone, label }) => (
          <Stack direction="horizontal" align="center" gap="snug" minWidth="none">
            <StatusDot status={tone} size="sm" aria-hidden />
            <Text as="span" size="supporting" truncate>
              {label}
            </Text>
          </Stack>
        ),
      },
      {
        id: 'from',
        header: 'From',
        gridWidth: 'minmax(0, 1fr)',
        minWidth: '6rem',
        cell: ({ d }) => <DeliveryFrom delivery={d} />,
      },
      {
        id: 'event',
        header: 'Event',
        gridWidth: '8rem',
        minWidth: '6rem',
        cell: ({ d }) => (
          <Text mono size="supporting" truncate title={d.eventType || d.kind}>
            {d.eventType || d.kind}
          </Text>
        ),
      },
      {
        id: 'result',
        header: 'Result',
        gridWidth: 'minmax(0, 1.4fr)',
        minWidth: '9rem',
        cell: ({ result }) => <ResultText result={result} runHref={runHref} />,
      },
      {
        id: 'time',
        header: 'Time',
        gridWidth: '5rem',
        minWidth: '4rem',
        align: 'right',
        cell: ({ duration }) => (
          <Text mono tabular size="supporting" color="muted" align="end">
            {duration}
          </Text>
        ),
      },
      {
        id: 'received',
        header: 'Received',
        gridWidth: '5rem',
        minWidth: '4.5rem',
        align: 'right',
        cell: ({ d }) => (
          <Text size="supporting" color="muted" align="end">
            <TimeAgo at={d.receivedAt} format={shortAgo} />
          </Text>
        ),
      },
    ],
    [runHref],
  );

  const loadingState = (
    <Stack gap="cozy" role="status" aria-label="Loading deliveries" aria-busy="true">
      <Skeleton shape="block" width="full" size="md" />
      <Skeleton shape="block" width="full" size="lg" />
      <Skeleton shape="block" width="full" size="lg" />
      <Skeleton shape="block" width="full" size="lg" />
    </Stack>
  );
  const errorState = error !== null && (
    <EmptyState
      bare
      icon="triangle-alert"
      title="Could not load deliveries"
      description={error}
      action={
        onRetry !== undefined ? (
          <Button size="xs" variant="ghost" onClick={onRetry}>
            Try again
          </Button>
        ) : undefined
      }
    />
  );
  // What takes the rows' place under the filters.
  const bodyState =
    rows.length > 0 ? undefined : loading ? loadingState : error !== null ? errorState : undefined;
  const emptyMessage =
    filter === 'all' ? `No deliveries${text.suffix}` : `No ${filter} deliveries${text.suffix}`;

  // Before any filtering there is nothing to keep, so the state stands alone.
  const alone = hasFiltered
    ? undefined
    : loading
      ? loadingState
      : error !== null && rows.length === 0
        ? errorState
        : rows.length === 0 &&
          !hasMore && (
            <EmptyState
              bare
              icon="clock"
              title={emptyMessage}
              description={emptyDescription(sourceName, eventType)}
            />
          );
  if (alone) {
    return (
      <Stack gap="snug">
        <SectionLabel>Deliveries</SectionLabel>
        {alone}
      </Stack>
    );
  }

  // The search reads the rows that are loaded, which with older pages left are not all there are.
  const searchPlaceholder = hasMore ? 'Search loaded deliveries…' : 'Search deliveries…';
  const searchRow = ({ d, status, label, result }: DeliveryTableRow, q: string) =>
    d.id.toLowerCase().includes(q) ||
    (d.eventType || d.kind).toLowerCase().includes(q) ||
    (deliveryFrom(d)?.toLowerCase().includes(q) ?? false) ||
    status.toLowerCase().includes(q) ||
    label.toLowerCase().includes(q) ||
    result.text.toLowerCase().includes(q);

  if (!isDesktop) {
    return (
      <Stack gap="snug">
        <SectionLabel>Deliveries</SectionLabel>
        <RecordCardView
          resetKey={filter}
          items={rows}
          getKey={({ d }) => d.id}
          noun="deliveries"
          searchFn={searchRow}
          searchPlaceholder={searchPlaceholder}
          emptyMessage={emptyMessage}
          emptyDescription={emptyDescription(sourceName, eventType)}
          emptyIcon="activity"
          bodyState={bodyState}
          quickFilters={
            <Stack direction="horizontal" align="center" gap="snug">
              <NativeSelect
                aria-label={text.aria}
                value={filter}
                onChange={(e) => onFilterChange(e.target.value as DeliveryFilter)}
              >
                {options.map((o) => (
                  <option key={o.value} value={o.value}>
                    {o.label}
                    {'count' in o ? ` (${o.count})` : ''}
                  </option>
                ))}
              </NativeSelect>
              {text.caption !== null && (
                <Stack shrink>
                  <Text size="caption" color="muted">
                    {text.caption}
                  </Text>
                </Stack>
              )}
            </Stack>
          }
          more={{ hasMore, loadingMore, onLoadMore: onLoadOlder }}
          renderCard={({ d, label, tone, duration, result }) => (
            <Stack gap="snug">
              <RecordCard
                title={d.id}
                mono
                subtitle={d.eventType || d.kind}
                trailing={<StatusChip status={tone}>{label}</StatusChip>}
                footer={<ResultText result={result} runHref={runHref} />}
                fields={[
                  {
                    label: 'Age',
                    value: (
                      <Text as="span" size="caption" truncate>
                        <TimeAgo at={d.receivedAt} format={shortAgo} />
                      </Text>
                    ),
                  },
                  { label: 'Time', value: duration },
                  ...(deliveryFrom(d) === null
                    ? []
                    : [{ label: 'From', value: deliveryFrom(d) ?? '' }]),
                ]}
                onClick={() => onToggleExpanded(expandedId === d.id ? null : d.id)}
                label={`Show payload for delivery ${d.id}`}
              />
              {expandedId === d.id && (
                <DeliveryDetail
                  delivery={d}
                  triggerId={triggerId}
                  onRedeliver={onRedeliver}
                  redeliverAllowed={redeliverAllowed}
                  agents={agents}
                  runHref={runHref}
                />
              )}
            </Stack>
          )}
        />
        <NextPageError error={error} hasRows={rows.length > 0} />
      </Stack>
    );
  }

  return (
    <Stack gap="snug">
      <SectionLabel>Deliveries</SectionLabel>
      <DataTable
        resetKey={filter}
        data={rows}
        columns={columns}
        getRowKey={({ d }) => d.id}
        noun="deliveries"
        columnToggle={false}
        maxHeight={TABLE_MAX_HEIGHT}
        emptyMessage={emptyMessage}
        {...(hasMore && { filteredEmptyMessage: 'No loaded delivery matches your search.' })}
        bodyState={bodyState}
        searchPlaceholder={searchPlaceholder}
        searchFn={searchRow}
        rowLabel={({ d }) => `Show payload for delivery ${d.id}`}
        quickFilters={
          <Stack direction="horizontal" align="center" gap="cozy">
            <SegmentedControl
              aria-label={text.aria}
              value={filter}
              onChange={(v) => onFilterChange(v as DeliveryFilter)}
              options={options}
            />
            {text.caption !== null && (
              <Text size="caption" color="muted">
                {text.caption}
              </Text>
            )}
          </Stack>
        }
        expandedKeys={new Set(expandedId === null ? [] : [expandedId])}
        onExpandedChange={(key, expanded) => onToggleExpanded(expanded ? key : null)}
        renderExpanded={({ d }) => (
          <DeliveryDetail
            delivery={d}
            triggerId={triggerId}
            onRedeliver={onRedeliver}
            redeliverAllowed={redeliverAllowed}
            agents={agents}
            runHref={runHref}
          />
        )}
        pagination={{
          pageSizeOptions: [10, 25, 50],
          defaultPageSize: 10,
          hasMore,
          loadingMore,
          onLoadMore: onLoadOlder,
        }}
      />
      <NextPageError error={error} hasRows={rows.length > 0} />
    </Stack>
  );
}
