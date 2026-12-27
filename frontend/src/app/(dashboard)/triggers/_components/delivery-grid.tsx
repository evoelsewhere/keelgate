'use client';

/**
 * @tier 3 — triggers-owned, with two feature-area consumers: the Triggers page
 * and the agent detail page (`agents/[slug]/_components/agent-triggers-tab.tsx`).
 * Stays Tier 3 deliberately: the grid renders delivery statuses, fan-out and
 * dispatch latency, Triggers vocabulary that promotion would spread into
 * `src/components/`.
 *
 * The delivery list: one row per arrival, and what the platform did with it.
 */

import { useMemo } from 'react';
import {
  Button,
  Card,
  DataTable,
  EmptyState,
  Skeleton,
  Stack,
  StatusDot,
  Text,
} from '@keelgate/hades';
import { RecordCard, TimeAgo } from '@keelgate/components';
import { RunLink } from './run-link';
import { useIsWide } from './use-is-wide';
import { RecordCardView } from './record-card-view';
import { StatusChip } from './status-chip';
import type { DataTableColumn } from '@keelgate/hades';
import { DeliveryFrom } from './delivery-from';
import {
  deliveryDotStatus,
  deliveryFrom,
  deliveryDuration,
  deliveryTriggerIdentity,
  formatTimestampUtc,
  shortId,
} from '../_types';
import type { DeliveryRow } from '../_types';
import { deliveryResult, deliveryStatusLabel } from '../_types/delivery-words';
import type { DeliveryResult } from '../_types/delivery-words';
import { DEFAULT_PAGE_SIZE, PAGE_SIZES } from '@keelgate/lib/pagination';
import { NextPageError } from './next-page-error';
import type { TriggerDeliveries } from './use-trigger-deliveries';

// ── View-model type ───────────────────────────────────────────────────────────

/**
 * DeliveryRow extended with what the cells show, computed once per row rather
 * than once per cell.
 */
interface DeliveryDisplayRow extends DeliveryRow {
  dot: ReturnType<typeof deliveryDotStatus>;
  label: string;
  identity: ReturnType<typeof deliveryTriggerIdentity>;
  result: DeliveryResult;
  arrivedVia: string;
}

/**
 * Where this arrival came from, one line under the trigger.
 *
 * A schedule and a manual fire have no source, and naming their kind is more
 * use than an empty line holding the row open.
 */
function computeArrivedVia(d: DeliveryRow, sourceName: (id: string) => string): string {
  if (d.kind === 'scheduled') return 'schedule';
  if (d.kind === 'manual') return 'manual fire';
  if (d.kind === 'event') return 'platform event';
  return d.sourceId === '' ? 'webhook' : sourceName(d.sourceId);
}

// ── Cells ─────────────────────────────────────────────────────────────────────

/** What came of the delivery; the run is a link where the page can name its run page. */
function Result({
  row,
  runHref,
  size,
}: {
  row: DeliveryDisplayRow;
  runHref: DeliveryGridProps['runHref'];
  size: 'supporting' | 'caption';
}) {
  const { result } = row;
  const href = result.runId === undefined ? undefined : runHref?.(row);
  return (
    <Text
      as="span"
      size={size}
      color="muted"
      truncate={href === undefined}
      {...(href !== undefined && { style: { display: 'block' } })}
      title={result.title ?? result.text}
    >
      {href === undefined ? result.text : <RunLink href={href}>{result.text}</RunLink>}
    </Text>
  );
}

// ── Column definitions ────────────────────────────────────────────────────────

function makeColumns(runHref: DeliveryGridProps['runHref']): DataTableColumn<DeliveryDisplayRow>[] {
  return [
    {
      id: 'status',
      header: 'Status',
      gridWidth: '7rem',
      minWidth: '6rem',
      locked: true,
      cell: (row) => (
        <Stack direction="horizontal" gap="snug" align="center" minWidth="none">
          <StatusDot status={row.dot} size="sm" aria-hidden />
          <Text as="span" size="supporting" truncate title={row.label}>
            {row.label}
          </Text>
        </Stack>
      ),
    },
    {
      id: 'trigger',
      header: 'Trigger',
      gridWidth: 'minmax(0, 1.2fr)',
      minWidth: '9rem',
      cell: (row) => (
        <Stack gap="tight" minWidth="none">
          {row.identity.kind === 'none' ? (
            <Text size="supporting" color="subtle" truncate>
              No trigger matched
            </Text>
          ) : (
            <Text
              size="supporting"
              weight="emphasis"
              mono={row.identity.kind === 'id'}
              color={row.identity.kind === 'id' ? 'muted' : undefined}
              truncate
              title={row.identity.kind === 'id' ? (row.triggerId ?? undefined) : row.identity.label}
            >
              {row.identity.label}
            </Text>
          )}
          <Text size="caption" color="subtle" truncate title={row.arrivedVia}>
            {row.arrivedVia}
          </Text>
        </Stack>
      ),
    },
    {
      id: 'from',
      header: 'From',
      gridWidth: '9rem',
      minWidth: '6rem',
      cell: (row) => <DeliveryFrom delivery={row} />,
    },
    {
      id: 'event',
      header: 'Event',
      gridWidth: '8rem',
      minWidth: '6rem',
      cell: (row) => (
        <Text size="supporting" mono truncate title={row.eventType}>
          {row.eventType}
        </Text>
      ),
    },
    {
      id: 'result',
      header: 'Result',
      gridWidth: 'minmax(0, 1fr)',
      minWidth: '9rem',
      cell: (row) => <Result row={row} runHref={runHref} size="supporting" />,
    },
    {
      id: 'duration',
      header: 'Time',
      gridWidth: '5rem',
      minWidth: '4rem',
      align: 'right',
      cell: (row) => (
        <Text mono tabular size="supporting" color="muted" align="end">
          {deliveryDuration(row)}
        </Text>
      ),
    },
    {
      id: 'received',
      header: 'Received',
      gridWidth: '5rem',
      minWidth: '4.5rem',
      align: 'right',
      cell: (row) => (
        <Text
          size="supporting"
          color="muted"
          align="end"
          title={formatTimestampUtc(row.receivedAt)}
        >
          <TimeAgo at={row.receivedAt} />
        </Text>
      ),
    },
  ];
}

// ── Narrow row ────────────────────────────────────────────────────────────────

/** One delivery on a narrow screen: the trigger and the outcome, then who and what it did. */
function DeliveryCard({
  row,
  onOpen,
  runHref,
}: {
  row: DeliveryDisplayRow;
  onOpen: (d: DeliveryRow) => void;
  runHref: DeliveryGridProps['runHref'];
}) {
  const title = row.identity.kind === 'none' ? 'No trigger matched' : row.identity.label;
  const from = deliveryFrom(row);
  return (
    <RecordCard
      title={title}
      mono={row.identity.kind === 'id'}
      subtitle={[row.arrivedVia, row.eventType].filter((x) => x !== '').join(', ')}
      trailing={<StatusChip status={row.dot}>{row.label}</StatusChip>}
      fields={[
        {
          label: 'Received',
          value: (
            <Text as="span" size="caption" truncate>
              <TimeAgo at={row.receivedAt} />
            </Text>
          ),
        },
        { label: 'Time', value: deliveryDuration(row) },
        ...(from === null ? [] : [{ label: 'From', value: from }]),
      ]}
      footer={<Result row={row} runHref={runHref} size="caption" />}
      onClick={() => onOpen(row)}
      label={`View payload and outcome for delivery ${shortId(row.id)}`}
    />
  );
}

// ── Search ────────────────────────────────────────────────────────────────────

function deliveryMatchesSearch(row: DeliveryDisplayRow, q: string): boolean {
  return (
    row.id.toLowerCase().includes(q) ||
    row.eventType.toLowerCase().includes(q) ||
    row.status.toLowerCase().includes(q) ||
    row.label.toLowerCase().includes(q) ||
    (row.identity.kind !== 'none' && row.identity.label.toLowerCase().includes(q)) ||
    (deliveryFrom(row)?.toLowerCase().includes(q) ?? false) ||
    row.arrivedVia.toLowerCase().includes(q)
  );
}

// ── Component ─────────────────────────────────────────────────────────────────

interface DeliveryGridProps {
  deliveries: DeliveryRow[];
  /** Resolves a webhook source id to its name for the row subtitle. */
  sourceName: (id: string) => string;
  onOpen: (d: DeliveryRow) => void;
  /** What the list says when there are no rows. */
  emptyMessage: string;
  /** Status filter or similar, rendered in the toolbar. */
  quickFilters?: React.ReactNode;
  /** A filter the page holds is narrowing the deliveries. */
  filtered?: boolean;
  /** Clears the page's filters, offered when they leave no deliveries. */
  onClearFilters?: () => void;
  /** The run page of a delivery's run, when the page can name it. Without it the run is text. */
  runHref?: (d: DeliveryRow) => string | undefined;
  /**
   * Changes whenever the filters upstream change. A new value goes back to the first page,
   * keeping the search text and the focus.
   */
  resetKey?: string;
  /** The server feed the rows come from; adds its loading and error states, and its next page to the pager. */
  paging?: Pick<TriggerDeliveries, 'loading' | 'loadingMore' | 'hasMore' | 'error' | 'loadOlder'> &
    Partial<Pick<TriggerDeliveries, 'retry'>>;
}

/** Why there are no rows: the feed is loading or failed, a filter left none, or none arrived. */
function NoDeliveries({
  emptyMessage,
  paging,
  filtered,
  onClearFilters,
}: Pick<DeliveryGridProps, 'emptyMessage' | 'paging' | 'filtered' | 'onClearFilters'>) {
  if (paging?.loading) {
    return (
      <Stack role="status" aria-label="Loading deliveries" gap="cozy" padding="comfortable">
        {Array.from({ length: 4 }, (_, i) => (
          <Skeleton key={i} shape="line" width="full" size="lg" />
        ))}
      </Stack>
    );
  }
  if (paging?.error != null) {
    return (
      <Stack role="alert">
        <EmptyState
          bare
          icon="triangle-alert"
          title="Deliveries did not load"
          description={paging.error}
          action={
            paging.retry === undefined ? undefined : (
              <Button variant="outline" onClick={paging.retry}>
                Try again
              </Button>
            )
          }
        />
      </Stack>
    );
  }
  return (
    <EmptyState
      bare
      icon="activity"
      title={emptyMessage.replace(/\.$/, '')}
      description={
        filtered
          ? 'Try a different filter.'
          : 'Each webhook, message or scheduled time that reaches a trigger appears here.'
      }
      action={
        filtered && onClearFilters !== undefined ? (
          <Button variant="outline" size="sm" onClick={onClearFilters}>
            Clear filters
          </Button>
        ) : undefined
      }
    />
  );
}

export function DeliveryGrid({
  deliveries,
  sourceName,
  onOpen,
  emptyMessage,
  quickFilters,
  filtered = false,
  onClearFilters,
  runHref,
  resetKey = '',
  paging,
}: DeliveryGridProps) {
  const rows = useMemo<DeliveryDisplayRow[]>(
    () =>
      deliveries.map((d) => ({
        ...d,
        dot: deliveryDotStatus(d.status),
        label: deliveryStatusLabel(d.status),
        identity: deliveryTriggerIdentity(d),
        result: deliveryResult(d),
        arrivedVia: computeArrivedVia(d, sourceName),
      })),
    [deliveries, sourceName],
  );

  const columns = useMemo(() => makeColumns(runHref), [runHref]);
  const isWide = useIsWide();
  // The search reads the rows that are loaded, which with older pages left are not all there are.
  const searchPlaceholder =
    paging?.hasMore === true ? 'Search loaded deliveries…' : 'Search deliveries…';
  const nothing =
    rows.length === 0 ? (
      <NoDeliveries
        emptyMessage={emptyMessage}
        paging={paging}
        filtered={filtered}
        {...(onClearFilters !== undefined && { onClearFilters })}
      />
    ) : undefined;

  return (
    <Stack gap="snug">
      {isWide ? (
        <DataTable
          resetKey={resetKey}
          data={rows}
          columns={columns}
          getRowKey={(row) => row.id}
          noun="deliveries"
          bodyState={nothing}
          onRowClick={onOpen}
          rowLabel={(row) => `View payload and outcome for delivery ${shortId(row.id)}`}
          searchFn={deliveryMatchesSearch}
          searchPlaceholder={searchPlaceholder}
          {...(paging?.hasMore === true && {
            filteredEmptyMessage: 'No loaded delivery matches your search.',
          })}
          quickFilters={quickFilters}
          pagination={{
            pageSizeOptions: PAGE_SIZES,
            defaultPageSize: DEFAULT_PAGE_SIZE,
            hasMore: paging?.hasMore,
            loadingMore: paging?.loadingMore,
            onLoadMore: paging?.loadOlder,
          }}
        />
      ) : (
        <RecordCardView
          resetKey={resetKey}
          // No rows: the search and the filters stay, so they can still be changed.
          bodyState={nothing && <Card>{nothing}</Card>}
          items={rows}
          getKey={(row) => row.id}
          noun="deliveries"
          searchFn={deliveryMatchesSearch}
          searchPlaceholder={searchPlaceholder}
          emptyMessage={emptyMessage}
          emptyIcon="activity"
          quickFilters={quickFilters}
          more={{
            hasMore: paging?.hasMore,
            loadingMore: paging?.loadingMore,
            onLoadMore: paging?.loadOlder,
          }}
          renderCard={(row) => <DeliveryCard row={row} onOpen={onOpen} runHref={runHref} />}
        />
      )}
      <NextPageError error={paging?.error ?? null} hasRows={rows.length > 0} />
    </Stack>
  );
}
