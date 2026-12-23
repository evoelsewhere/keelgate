'use client';

/**
 * @tier 3 — events-scoped. The Events page: the heading, the events with their live control, the
 * history footer and the open event's dialog.
 */

import { useEffect, useRef, useState } from 'react';
import { Callout, Stack, Text } from '@keelgate/hades';
import { PageHeader } from '@keelgate/components';
import { useBrand } from '@keelgate/theme/brand-provider';
import { NO_FILTERS, isFiltered } from '../_types';
import type { EventFilters } from '../_types';
import type { EventFeed } from '../_hooks/use-event-feed';
import { HistoryFooter, LiveControl, NewEventsButton, findEvent } from './event-parts';
import { EventDetailModal } from './event-detail-modal';
import { EventsTable } from './events-table';

/**
 * How long a reconnect stays quiet. The platform ends streams as part of its normal work, and a
 * browser waits about three seconds before it opens the next one.
 */
export const RECONNECT_QUIET_MS = 6000;

/** Mounted for one reconnect, so each one gets its own wait. */
function LateReconnect() {
  const [late, setLate] = useState(false);
  useEffect(() => {
    const timer = setTimeout(() => setLate(true), RECONNECT_QUIET_MS);
    return () => clearTimeout(timer);
  }, []);
  return late ? (
    <Callout variant="warning">
      <Text size="caption">
        The live stream dropped and is reconnecting. Events that happen meanwhile appear once it is
        back.
      </Text>
    </Callout>
  ) : null;
}

export interface EventsPageProps {
  feed: EventFeed;
  filters: EventFilters;
  onFiltersChange: (next: EventFilters) => void;
  /** The platform event types for the Event filter. */
  eventTypes: string[];
  /** The deployment's trace URL template; empty when tracing has no UI. */
  traceUrlTemplate: string;
  /** The event whose detail opens with the page, for stories. */
  initialOpenId?: string | null;
}

export function EventsPage({
  feed,
  filters,
  onFiltersChange,
  eventTypes,
  traceUrlTemplate,
  initialOpenId = null,
}: EventsPageProps) {
  const { productName } = useBrand();
  const [openId, setOpenId] = useState<string | null>(initialOpenId);
  const open = findEvent(feed.events, openId);

  // New events wait while the reader is below the top of the list, so no row moves under them.
  const top = useRef<HTMLDivElement>(null);
  const { hold } = feed;
  useEffect(() => {
    const mark = top.current;
    if (!mark || !hold || typeof IntersectionObserver === 'undefined') return;
    const observer = new IntersectionObserver(([entry]) => hold(!entry!.isIntersecting));
    observer.observe(mark);
    return () => observer.disconnect();
  }, [hold]);
  const showNew = () => {
    feed.showPending();
    top.current?.scrollIntoView?.({ block: 'start' });
  };

  return (
    <Stack gap="comfortable">
      <PageHeader
        title="Events"
        description="What happened, who did it and what caused it."
        about={`Everything that happens on ${productName}: runs and their sandboxes, trigger deliveries, budgets, sign-ins and tokens, and every change to agents, policy and triggers.`}
      />

      {feed.stream === 'reconnecting' && <LateReconnect />}

      <Stack gap="cozy">
        <Stack ref={top} />
        {feed.error === null && feed.pending > 0 && (
          <Stack direction="horizontal" justify="center">
            <NewEventsButton feed={{ pending: feed.pending, showPending: showNew }} />
          </Stack>
        )}
        <EventsTable
          feed={feed}
          filters={filters}
          onFiltersChange={onFiltersChange}
          eventTypes={eventTypes}
          filtered={isFiltered(filters)}
          onClearFilters={() => onFiltersChange(NO_FILTERS)}
          onOpen={setOpenId}
          // With no first page there is no stream to describe.
          live={feed.error === null ? <LiveControl feed={feed} /> : null}
        />
        <HistoryFooter feed={feed} />
      </Stack>

      {open !== undefined && (
        <EventDetailModal
          event={open}
          events={feed.events}
          principals={feed.principals}
          traceUrlTemplate={traceUrlTemplate}
          onOpen={setOpenId}
          onClose={() => setOpenId(null)}
        />
      )}
    </Stack>
  );
}
