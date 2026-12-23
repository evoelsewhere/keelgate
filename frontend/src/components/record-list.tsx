'use client';

/**
 * @tier 2 — App-level shared layout (no keelgate domain knowledge). Used by: agents, environments,
 * events.
 *
 * The narrow form of a table: the table's search, its filters with the count beside them, and one
 * card holding a `RecordCard` row per record. A page
 * swaps it in for its `DataTable` below `TABLE_BREAKPOINT` (`useFitsTable`), where columns can no
 * longer share a row. It carries the same data and the same row action; the caller decides what a
 * card says, so the most important figure leads and the detail sits behind the card's own link.
 *
 * Filters and sorting that the table keeps in its headers belong in `toolbar`, as controls that fit
 * a phone, or are left to the page's detail view.
 *
 * @promote-to-tier-1 if: a surface outside the dashboard needs it; Hades candidate, which needs
 * human approval before any Hades change.
 */
import { Fragment, useMemo, useState, type ReactNode } from 'react';
import { Button, EmptyState, Icon, Input, Stack, Text } from '@keelgate/hades';
import { nounFor } from '@keelgate/utils/format';
import { RecordCardList } from './record-card';

export interface RecordListProps<T> {
  data: T[];
  getRowKey: (row: T) => string;
  /** Orders the cards by this text, as the table's default sort does. Leave out to keep `data`'s order. */
  sortBy?: (row: T) => string;
  /** One row as a `RecordCard`, which owns the row's click, keyboard and label. */
  renderItem: (row: T) => ReactNode;
  /** What the rows are, plural, for the count: "agents". */
  noun: string;
  /** Says how many rows show. Turn it off where another control already does. */
  showCount?: boolean;
  searchPlaceholder?: string;
  /** Filters the rows by the search text, which comes in lower case. Leave it out for a list with no search box. */
  searchFn?: (row: T, query: string) => boolean;
  /** Controls under the search box, such as a filter row. */
  toolbar?: ReactNode;
  /** A filter held by the page is narrowing the rows. */
  filtered?: boolean;
  /** Clears the page's filters. "Clear filters" calls it after clearing the search. */
  onClearFilters?: () => void;
  emptyMessage?: string;
  filteredEmptyMessage?: string;
  /** A loading, error or empty state of the page's own, shown in place of the cards. */
  bodyState?: ReactNode;
}

export function RecordList<T>({
  data,
  getRowKey,
  sortBy,
  renderItem,
  noun,
  showCount = true,
  searchPlaceholder = 'Search…',
  searchFn,
  toolbar,
  filtered = false,
  onClearFilters,
  emptyMessage = 'Nothing here yet.',
  filteredEmptyMessage = 'Nothing matches your search.',
  bodyState,
}: RecordListProps<T>) {
  const [query, setQuery] = useState('');
  const rows = useMemo(() => {
    // Lower case, as the table passes it, so one search function serves both.
    const q = query.trim().toLowerCase();
    const found = searchFn && q !== '' ? data.filter((row) => searchFn(row, q)) : data;
    return sortBy ? [...found].sort((a, b) => sortBy(a).localeCompare(sortBy(b))) : found;
  }, [data, query, searchFn, sortBy]);

  const searching = query.trim() !== '';
  const isFiltered = searching || filtered;
  const clearFilters = () => {
    setQuery('');
    onClearFilters?.();
  };
  const counted = showCount && bodyState === undefined && rows.length > 0;

  return (
    <Stack gap="cozy" data-slot="record-list">
      {searchFn && (
        <Input
          type="search"
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          placeholder={searchPlaceholder}
          aria-label={searchPlaceholder}
          startAdornment={<Icon name="search" size="2xs" label="" />}
        />
      )}
      {(toolbar !== undefined || counted) && (
        <Stack direction="horizontal" align="center" justify="between" gap="cozy" wrap>
          {toolbar !== undefined && (
            <Stack minWidth="none" maxWidth="full">
              {toolbar}
            </Stack>
          )}
          {counted && (
            <Text size="caption" color="subtle" tabular>
              {rows.length === data.length ? rows.length : `${rows.length} of ${data.length}`}{' '}
              {nounFor(data.length, noun)}
            </Text>
          )}
        </Stack>
      )}
      {bodyState ??
        (rows.length === 0 ? (
          <EmptyState
            icon="search-x"
            title={isFiltered ? filteredEmptyMessage : emptyMessage}
            description={
              searching
                ? 'Try a different search.'
                : filtered
                  ? 'Try a different filter.'
                  : 'Rows show here as they are added.'
            }
            action={
              searching || (filtered && onClearFilters !== undefined) ? (
                <Button variant="outline" size="sm" onClick={clearFilters}>
                  Clear filters
                </Button>
              ) : undefined
            }
          />
        ) : (
          <RecordCardList>
            {rows.map((row) => (
              <Fragment key={getRowKey(row)}>{renderItem(row)}</Fragment>
            ))}
          </RecordCardList>
        ))}
    </Stack>
  );
}
