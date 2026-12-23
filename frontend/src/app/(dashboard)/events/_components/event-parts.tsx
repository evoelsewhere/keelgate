'use client';

/**
 * @tier 3 — events-scoped. The pieces around the events list: the area filter, the live status
 * with its pause control, the "N new events" button, the history footer, the principal badge and
 * the loading and empty states.
 */

import {
  Badge,
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  EmptyState,
  Icon,
  SegmentedControl,
  Skeleton,
  Stack,
  StatusDot,
  Text,
} from '@keelgate/hades';
import { PrincipalBadge, ScrollRow, type PrincipalType } from '@keelgate/components';
import { TABS, categoryOf, tabCategories } from '../_types';
import type { EventFilters, EventPrincipalType, EventTab, KeelgateEvent } from '../_types';
import type { EventFeed, StreamState } from '../_hooks/use-event-feed';

const WIRE_TYPE: Partial<Record<EventPrincipalType, PrincipalType>> = {
  TRIGGER: 'SERVICE',
  USER: 'HUMAN',
};

/** The wire principal types drawn with the shared badge. The platform itself reads System. */
export function EventPrincipalBadge({ type }: { type: EventPrincipalType }) {
  if (type === 'SYSTEM')
    return (
      <Badge variant="secondary" size="sm">
        System
      </Badge>
    );
  return <PrincipalBadge type={WIRE_TYPE[type] ?? type} />;
}

export function NewBadge() {
  return (
    <Badge variant="default" size="sm">
      New
    </Badge>
  );
}

type FilterProps = { filters: EventFilters; onChange: (next: EventFilters) => void };

/** The areas people open most, offered as they are; the rest are behind "More". */
const SHOWN_AREAS: EventTab[] = ['all', 'runs', 'triggers', 'policy', 'identity'];

/** One area at a time, as the API takes it. An area drops any type filter from another one. */
export function AreaFilter({ filters, onChange }: FilterProps) {
  const choose = (tab: EventTab) => {
    const categories = tabCategories(tab);
    onChange({
      ...filters,
      tab,
      types:
        tab === 'all'
          ? filters.types
          : filters.types.filter((t) => categories.includes(categoryOf(t))),
    });
  };
  const shown = SHOWN_AREAS.map((area) => TABS.find((t) => t.value === area)!);
  const more = TABS.filter((t) => !SHOWN_AREAS.includes(t.value));
  const chosen = more.find((t) => t.value === filters.tab);
  return (
    <ScrollRow>
      <Stack direction="horizontal" align="center" gap="tight">
        <SegmentedControl
          aria-label="Filter events by area"
          value={filters.tab}
          onChange={(v) => choose(v as EventTab)}
          options={shown.map(({ value, label }) => ({ value, label }))}
        />
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button
              size="sm"
              variant={chosen ? 'outline' : 'ghost'}
              aria-label={chosen ? `More areas, showing ${chosen.label}` : 'More areas'}
            >
              {chosen?.label ?? 'More'}
              <Icon name="chevron-down" size="2xs" label="" />
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="start">
            {more.map((t) => (
              <DropdownMenuItem key={t.value} onSelect={() => choose(t.value)}>
                {t.label}
              </DropdownMenuItem>
            ))}
          </DropdownMenuContent>
        </DropdownMenu>
      </Stack>
    </ScrollRow>
  );
}

const STREAM_COPY: Record<StreamState, { label: string; hint: string }> = {
  live: { label: 'Live', hint: 'New events appear as they happen.' },
  paused: { label: 'Paused', hint: 'New events wait until you resume.' },
  reconnecting: { label: 'Reconnecting', hint: 'The live stream dropped. Retrying.' },
  search: {
    label: 'Paused (search active)',
    hint: 'Showing matching history only. Clear the search to resume live updates.',
  },
};

/** Whether the feed is live, with the control that pauses it. */
export function LiveControl({ feed }: { feed: Pick<EventFeed, 'stream' | 'setPaused'> }) {
  const copy = STREAM_COPY[feed.stream];
  return (
    <Stack direction="horizontal" align="center" gap="cozy" shrink={false}>
      <Stack direction="horizontal" align="center" gap="snug" title={copy.hint}>
        <StatusDot
          size="sm"
          status={
            feed.stream === 'live'
              ? 'healthy'
              : feed.stream === 'reconnecting'
                ? 'degraded'
                : 'muted'
          }
          pulse={feed.stream === 'live' || feed.stream === 'reconnecting'}
          glow={feed.stream === 'live'}
        />
        <Text as="span" size="supporting" weight="emphasis">
          {copy.label}
        </Text>
      </Stack>
      {(feed.stream === 'live' || feed.stream === 'paused') && (
        <Button
          size="xs"
          variant="secondary"
          onClick={() => feed.setPaused(feed.stream === 'live')}
        >
          <Icon name={feed.stream === 'live' ? 'pause' : 'play'} size="2xs" />
          {feed.stream === 'live' ? 'Pause' : 'Resume'}
        </Button>
      )}
    </Stack>
  );
}

/** Shown beside the live control while events are held back. */
export function NewEventsButton({ feed }: { feed: Pick<EventFeed, 'pending' | 'showPending'> }) {
  if (feed.pending === 0) return null;
  return (
    <Button size="xs" variant="accent-outline" shape="pill" onClick={feed.showPending}>
      <Icon name="arrow-up" size="2xs" />
      {feed.pending} new {feed.pending === 1 ? 'event' : 'events'}
    </Button>
  );
}

/** Under the table: load the next page back, or say the history ends here. */
export function HistoryFooter({
  feed,
}: {
  feed: Pick<EventFeed, 'hasMore' | 'loadingMore' | 'loadOlder' | 'events' | 'olderError'>;
}) {
  if (feed.events.length === 0) return null;
  if (feed.hasMore)
    return (
      <Stack gap="snug" align="center">
        {feed.olderError !== null && (
          <Text size="caption" color="status-error">
            Could not load older events: {feed.olderError}
          </Text>
        )}
        <Button size="xs" variant="secondary" disabled={feed.loadingMore} onClick={feed.loadOlder}>
          <Icon name={feed.loadingMore ? 'loader' : 'arrow-down'} size="2xs" />
          {feed.loadingMore ? 'Loading older events' : 'Load older events'}
        </Button>
      </Stack>
    );
  return (
    <Text size="caption" color="subtle" align="center">
      No older events.
    </Text>
  );
}

/** The first page has not landed. */
export function FeedLoading({ rows = 10 }: { rows?: number }) {
  return (
    <Stack gap="cozy" padding="cozy" role="status" aria-label="Loading events" aria-busy="true">
      {Array.from({ length: rows }, (_, i) => (
        <Skeleton key={i} shape="block" width="full" size="md" />
      ))}
    </Stack>
  );
}

/** No rows: an error, a search or filter that matches nothing, or a tenant with no events yet. */
export function FeedEmpty({
  feed,
  filtered,
  onClearFilters,
  bare,
}: {
  feed: Pick<EventFeed, 'error' | 'retry' | 'stream'>;
  filtered: boolean;
  onClearFilters: () => void;
  /** Inside the table, which is a card already. */
  bare: boolean;
}) {
  if (feed.error !== null)
    return (
      <EmptyState
        bare={bare}
        icon="triangle-alert"
        title="Events did not load"
        description={feed.error}
        action={
          <Button size="xs" variant="secondary" onClick={feed.retry}>
            <Icon name="refresh-cw" size="2xs" />
            Try again
          </Button>
        }
      />
    );
  if (feed.stream === 'search')
    return (
      <EmptyState
        bare={bare}
        icon="search-x"
        title="No events match this search"
        description="The feed is paused while you search. Clear the search to resume live updates."
        action={
          <Button size="xs" variant="secondary" onClick={onClearFilters}>
            Clear search and filters
          </Button>
        }
      />
    );
  if (filtered)
    return (
      <EmptyState
        bare={bare}
        icon="search-x"
        title="No events match these filters"
        description="New events that match will appear here while the feed is live."
        action={
          <Button size="xs" variant="secondary" onClick={onClearFilters}>
            Clear filters
          </Button>
        }
      />
    );
  return (
    <EmptyState
      bare={bare}
      icon="activity"
      title="No events yet"
      description="Runs, triggers and changes to agents or policy appear here."
    />
  );
}

/** The loaded events this event caused. */
export function effectsOf(event: KeelgateEvent, all: KeelgateEvent[]): KeelgateEvent[] {
  return all.filter((e) => e.keelgatecausedby === event.id);
}

/** The event with this id among those loaded. */
export function findEvent(
  events: KeelgateEvent[],
  id: string | null | undefined,
): KeelgateEvent | undefined {
  return id == null ? undefined : events.find((e) => e.id === id);
}
