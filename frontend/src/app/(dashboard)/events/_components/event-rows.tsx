'use client';

/**
 * @tier 3 — events-scoped. The events on a phone or tablet: search with the filters behind a button,
 * the areas, the live control, then a row per event with what happened and when, and who on what.
 */

import {
  Button,
  Checkbox,
  Icon,
  Input,
  Popover,
  PopoverContent,
  PopoverTrigger,
  SectionLabel,
  Stack,
  StatusDot,
  Text,
  type DataTableServerFilter,
} from '@keelgate/hades';
import { RecordCard, RecordCardList, TimeAgo } from '@keelgate/components';
import { eventSummary, eventTone, principalName, resourceOf } from '../_types';
import type { EventFilters } from '../_types';
import { CauseLink } from './event-cells';
import { NewBadge } from './event-parts';
import type { EventRow } from './events-table';

type Lists = Record<'types' | 'principals' | 'agents', DataTableServerFilter>;

// The event types are many, so they come last.
const GROUPS: { key: keyof Lists; title: string }[] = [
  { key: 'principals', title: 'By' },
  { key: 'agents', title: 'Agent' },
  { key: 'types', title: 'Event type' },
];

/** The column filters of the table, in one panel. */
function FilterButton({ lists, onClear }: { lists: Lists; onClear: () => void }) {
  const chosen = GROUPS.reduce((n, g) => n + lists[g.key].selected.size, 0);
  return (
    <Popover>
      <PopoverTrigger asChild>
        <Button variant="outline" style={{ minHeight: 40 }}>
          <Icon name="filter" size="2xs" label="" />
          {chosen === 0 ? 'Filters' : `Filters (${chosen})`}
        </Button>
      </PopoverTrigger>
      <PopoverContent align="end">
        <Stack gap="relaxed" overflowY="auto" style={{ maxHeight: '60vh' }}>
          {chosen > 0 && (
            <Stack align="start">
              <Button size="sm" variant="outline" onClick={onClear}>
                Clear filters
              </Button>
            </Stack>
          )}
          {GROUPS.map(({ key, title }) => {
            const list = lists[key];
            return (
              <Stack key={key} gap="tight" role="group" aria-label={title}>
                <SectionLabel>{title}</SectionLabel>
                {list.options.map((option) => (
                  <Stack
                    key={option.value}
                    direction="horizontal"
                    align="center"
                    gap="snug"
                    style={{ minHeight: 32 }}
                  >
                    <Checkbox
                      checked={list.selected.has(option.value)}
                      onChange={() => list.onToggle(option.value)}
                      aria-label={option.label}
                    />
                    <Text size="caption" mono={list.mono} style={{ overflowWrap: 'anywhere' }}>
                      {option.label}
                    </Text>
                  </Stack>
                ))}
              </Stack>
            );
          })}
        </Stack>
      </PopoverContent>
    </Popover>
  );
}

export function EventRows({
  rows,
  filters,
  onFiltersChange,
  lists,
  areas,
  live,
  bodyState,
  onOpen,
}: {
  rows: EventRow[];
  filters: EventFilters;
  onFiltersChange: (next: EventFilters) => void;
  lists: Lists;
  areas: React.ReactNode;
  live: React.ReactNode;
  /** Loading, failure or nothing to show, in place of the rows. */
  bodyState?: React.ReactNode;
  onOpen: (id: string) => void;
}) {
  return (
    <Stack gap="cozy" minWidth="none">
      <Stack direction="horizontal" align="center" gap="snug">
        <Stack grow minWidth="none">
          <Input
            type="search"
            aria-label="Search events"
            placeholder="Search events…"
            value={filters.query}
            onChange={(e) => onFiltersChange({ ...filters, query: e.target.value })}
            startAdornment={<Icon name="search" size="2xs" label="" />}
          />
        </Stack>
        <FilterButton
          lists={lists}
          onClear={() => onFiltersChange({ ...filters, types: [], principals: [], agents: [] })}
        />
      </Stack>
      {areas}
      <Stack direction="horizontal" align="center" justify="between" gap="snug" wrap>
        <Text size="caption" color="subtle" tabular>
          {/* While loading or after a failure there is no count to give. */}
          {bodyState === undefined &&
            `${rows.length} ${rows.length === 1 ? 'event' : 'events'} loaded`}
        </Text>
        {live}
      </Stack>
      {bodyState ?? (
        <RecordCardList>
          {rows.map(({ e, cause, delegator, fresh }) => {
            const resource = resourceOf(e);
            const who = principalName(e);
            return (
              <RecordCard
                key={e.id}
                title={eventSummary(e)}
                label={`Open event ${eventSummary(e)}`}
                onClick={() => onOpen(e.id)}
                leading={
                  <Stack justify="center" style={{ height: 20 }}>
                    <StatusDot status={eventTone(e.type)} size="sm" />
                  </Stack>
                }
                trailing={
                  <Stack direction="horizontal" align="center" gap="snug">
                    {fresh && <NewBadge />}
                    <Text size="caption" color="subtle" style={{ whiteSpace: 'nowrap' }}>
                      <TimeAgo at={e.time} />
                    </Text>
                  </Stack>
                }
                fields={[
                  { label: 'By', value: delegator === undefined ? who : `${who} for ${delegator}` },
                  { label: 'On', value: `${resource.kind} ${resource.label}` },
                ]}
                footer={
                  e.keelgatecausedby === undefined ? undefined : (
                    <Stack direction="horizontal" minWidth="none">
                      <CauseLink cause={cause} compact={false} flush onOpen={onOpen} />
                    </Stack>
                  )
                }
              />
            );
          })}
        </RecordCardList>
      )}
    </Stack>
  );
}
