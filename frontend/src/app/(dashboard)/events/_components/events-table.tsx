'use client';

/**
 * @tier 3 — events-scoped. The events list. From 1100 px a table with one line per event and
 * searchable multi-select filters on the Event, By and Agent headers; below that, rows with the
 * filters behind a button. A row opens the detail.
 */

import { useMemo } from 'react';
import { DataTable, Stack, StatusDot, Text } from '@keelgate/hades';
import { TimeAgo, useFitsTable, useMinWidth } from '@keelgate/components';
import type {
  DataTableColumn,
  DataTableFilterOption,
  DataTableServerFilter,
} from '@keelgate/hades';
import {
  categoryOf,
  eventSummary,
  eventTone,
  formatUtc,
  resourceOf,
  tabCategories,
  traceIdOf,
} from '../_types';
import type { EventFilters, KeelgateEvent } from '../_types';
import type { EventFeed } from '../_hooks/use-event-feed';
import { typeOptions } from '../_lib/event-words';
import { CauseLink, EventBy } from './event-cells';
import { AreaFilter, EventPrincipalBadge, FeedEmpty, FeedLoading, NewBadge } from './event-parts';
import { EventRows } from './event-rows';

/** An event with what its row shows of the events and people around it. */
export interface EventRow {
  e: KeelgateEvent;
  /** The loaded event that caused this one. */
  cause?: KeelgateEvent;
  delegator?: string;
  fresh: boolean;
}

type ListKey = 'types' | 'agents' | 'principals';

/** A server-mode filter over one of the filter lists. */
function listFilter(
  filters: EventFilters,
  onChange: (next: EventFilters) => void,
  key: ListKey,
  options: DataTableFilterOption[],
  mono = false,
): DataTableServerFilter {
  const selected = filters[key];
  // A selected value the feed has not shown yet still needs its option.
  const missing = selected
    .filter((v) => !options.some((o) => o.value === v))
    .map((v) => ({ value: v, label: v }));
  return {
    mode: 'server',
    searchable: true,
    mono,
    options: [...options, ...missing],
    selected: new Set(selected),
    onToggle: (value) =>
      onChange({
        ...filters,
        [key]: selected.includes(value)
          ? selected.filter((v) => v !== value)
          : [...selected, value],
      }),
    onClear: () => onChange({ ...filters, [key]: [] }),
  };
}

export interface EventsTableProps {
  feed: EventFeed;
  filters: EventFilters;
  onFiltersChange: (next: EventFilters) => void;
  eventTypes: string[];
  filtered: boolean;
  onClearFilters: () => void;
  onOpen: (id: string) => void;
  /** The live state and its control, at the end of the toolbar. */
  live: React.ReactNode;
}

export function EventsTable({
  feed,
  filters,
  onFiltersChange,
  eventTypes,
  filtered,
  onClearFilters,
  onOpen,
  live,
}: EventsTableProps) {
  const wide = useFitsTable();
  // Below this a cause is an icon, so the event's own words keep the room.
  const roomy = useMinWidth(1280);

  const rows = useMemo<EventRow[]>(() => {
    const byId = new Map(feed.events.map((e) => [e.id, e]));
    const names = new Map(feed.principals.map((p) => [p.subject, p.name]));
    return feed.events.map((e) => ({
      e,
      ...(e.keelgatecausedby !== undefined && { cause: byId.get(e.keelgatecausedby) }),
      ...(e.keelgatedelegator !== undefined && {
        delegator: names.get(e.keelgatedelegator) ?? e.keelgatedelegator,
      }),
      fresh: feed.freshIds.has(e.id),
    }));
  }, [feed.events, feed.freshIds, feed.principals]);

  // The platform's types, and any the feed has shown that the catalog did not list.
  const catalog = useMemo(
    () => [...new Set([...eventTypes, ...feed.types])].sort(),
    [eventTypes, feed.types],
  );
  const lists = useMemo(() => {
    const categories = tabCategories(filters.tab);
    // A chosen type keeps its words when neither the catalog nor the feed lists it.
    const types = [
      ...new Set([
        ...catalog.filter((t) => categories.length === 0 || categories.includes(categoryOf(t))),
        ...filters.types,
      ]),
    ];
    return {
      types: listFilter(filters, onFiltersChange, 'types', typeOptions(types)),
      principals: listFilter(
        filters,
        onFiltersChange,
        'principals',
        feed.principals.map((p) => ({ value: p.subject, label: p.name })),
      ),
      agents: listFilter(
        filters,
        onFiltersChange,
        'agents',
        feed.agents.map((a) => ({ value: a, label: a })),
        true,
      ),
    };
  }, [filters, onFiltersChange, catalog, feed.principals, feed.agents]);

  const columns = useMemo<DataTableColumn<EventRow>[]>(
    () => [
      {
        id: 'time',
        header: 'Time',
        gridWidth: '5.5rem',
        minWidth: '5.5rem',
        cell: ({ e }) => (
          <Text size="supporting" color="muted" title={formatUtc(e.time)}>
            <TimeAgo at={e.time} />
          </Text>
        ),
      },
      {
        id: 'event',
        header: 'Event',
        gridWidth: 'minmax(0, 1.4fr)',
        minWidth: '14rem',
        locked: true,
        filter: lists.types,
        cell: ({ e, cause, fresh }) => (
          // One height for every row, whether or not it has a cause to press.
          <Stack
            direction="horizontal"
            align="center"
            gap="snug"
            minWidth="none"
            style={{ height: 28 }}
          >
            <StatusDot status={eventTone(e.type)} size="sm" />
            <Text size="supporting" weight="emphasis" truncate title={eventSummary(e)}>
              {eventSummary(e)}
            </Text>
            {e.keelgatecausedby !== undefined && (
              <CauseLink cause={cause} compact={!roomy} onOpen={onOpen} />
            )}
            {fresh && <NewBadge />}
          </Stack>
        ),
      },
      {
        id: 'by',
        header: 'By',
        gridWidth: 'minmax(0, 1fr)',
        minWidth: '9rem',
        filter: lists.principals,
        cell: ({ e, delegator }) => <EventBy event={e} delegator={delegator} />,
      },
      {
        id: 'on',
        header: 'On',
        gridWidth: 'minmax(0, 1fr)',
        minWidth: '9rem',
        cell: ({ e }) => {
          const r = resourceOf(e);
          return (
            <Stack direction="horizontal" align="baseline" gap="snug" minWidth="none">
              <Text size="supporting" color="muted" style={{ whiteSpace: 'nowrap' }}>
                {r.kind}
              </Text>
              {/* An account link's subject ends in the outside user id, which is not shown. */}
              <Text
                size="supporting"
                mono
                truncate
                title={r.kind === 'Account link' ? r.label : e.subject}
              >
                {r.label}
              </Text>
            </Stack>
          );
        },
      },
      {
        id: 'type',
        header: 'Type',
        gridWidth: '16rem',
        defaultVisible: false,
        cell: ({ e }) => (
          <Text size="caption" mono color="muted" truncate title={e.type}>
            {e.type}
          </Text>
        ),
      },
      {
        id: 'principalType',
        header: 'Principal type',
        gridWidth: '7rem',
        defaultVisible: false,
        cell: ({ e }) => (
          <Stack direction="horizontal">
            <EventPrincipalBadge type={e.keelgateprincipaltype} />
          </Stack>
        ),
      },
      {
        id: 'agent',
        header: 'Agent',
        gridWidth: '10rem',
        defaultVisible: false,
        filter: lists.agents,
        cell: ({ e }) => (
          <Text size="supporting" mono color="muted" truncate>
            {e.keelgateagent ?? ''}
          </Text>
        ),
      },
      {
        id: 'trace',
        header: 'Trace',
        gridWidth: '8rem',
        defaultVisible: false,
        cell: ({ e }) => (
          <Text size="caption" mono color="muted" truncate>
            {traceIdOf(e.traceparent)?.slice(0, 12) ?? ''}
          </Text>
        ),
      },
    ],
    [lists, roomy, onOpen],
  );

  // Loading, failure and no rows keep the toolbar and the header in place, so a filter that
  // matches nothing can be changed back.
  const bodyState = feed.loading ? (
    <FeedLoading />
  ) : rows.length === 0 ? (
    <FeedEmpty feed={feed} filtered={filtered} onClearFilters={onClearFilters} bare={wide} />
  ) : undefined;

  const areas = <AreaFilter filters={filters} onChange={onFiltersChange} />;

  if (!wide) {
    return (
      <EventRows
        rows={rows}
        filters={filters}
        onFiltersChange={onFiltersChange}
        lists={lists}
        areas={areas}
        live={live}
        bodyState={bodyState}
        onOpen={onOpen}
      />
    );
  }
  return (
    <DataTable
      data={rows}
      columns={columns}
      getRowKey={({ e }) => e.id}
      noun="events"
      quickFilters={areas}
      toolbarActions={live}
      searchQuery={filters.query}
      onSearchChange={(query) => onFiltersChange({ ...filters, query })}
      searchPlaceholder="Search events…"
      bodyState={bodyState}
      onRowClick={({ e }) => onOpen(e.id)}
      rowLabel={({ e }) => `Open event ${eventSummary(e)}`}
    />
  );
}
