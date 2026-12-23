'use client';

/**
 * @tier 3 — model-gateway-scoped. Promote to src/components/ if a second feature needs this.
 *
 * The phone form of a Model Gateway table: a search box, the page's quick filters and actions, then
 * the records as cards, a page at a time. The table keeps its own toolbar; this is the same
 * controls for the layout that has no columns.
 */
import { useMemo, useState } from 'react';
import { Button, EmptyState, Input, Stack, Text } from '@keelgate/hades';
import { RecordCardList } from '@keelgate/components';
import { nounFor } from '@keelgate/utils/format';

const PAGE_SIZE = 20;

export interface NarrowRecordListProps<T> {
  /** The records after the page's own quick filters. */
  items: readonly T[];
  getKey: (item: T) => string;
  renderCard: (item: T) => React.ReactNode;
  searchFn?: (item: T, query: string) => boolean;
  searchPlaceholder?: string;
  /** What the records are called, plural: "models". */
  noun: string;
  quickFilters?: React.ReactNode;
  toolbarActions?: React.ReactNode;
  /** Shown instead of the records, for example a load error. */
  error?: React.ReactNode;
  emptyMessage: string;
  filteredEmptyMessage: string;
}

export function NarrowRecordList<T>({
  items,
  getKey,
  renderCard,
  searchFn,
  searchPlaceholder,
  noun,
  quickFilters,
  toolbarActions,
  error,
  emptyMessage,
  filteredEmptyMessage,
}: NarrowRecordListProps<T>) {
  const [query, setQuery] = useState('');
  const [shown, setShown] = useState(PAGE_SIZE);

  const matches = useMemo(() => {
    const q = query.trim().toLowerCase();
    return q && searchFn ? items.filter((item) => searchFn(item, q)) : items;
  }, [items, query, searchFn]);
  const visible = matches.slice(0, shown);
  const remaining = matches.length - visible.length;

  return (
    <Stack gap="snug">
      {searchFn ? (
        <Input
          type="search"
          aria-label={searchPlaceholder ?? `Search ${noun}`}
          placeholder={searchPlaceholder}
          value={query}
          onChange={(e) => {
            setQuery(e.target.value);
            setShown(PAGE_SIZE);
          }}
        />
      ) : null}
      {quickFilters ? <Stack overflow="auto">{quickFilters}</Stack> : null}
      <Stack direction="horizontal" align="center" justify="between" gap="snug" wrap>
        <Text size="caption" color="subtle">
          {matches.length} {nounFor(matches.length, noun)}
        </Text>
        {toolbarActions}
      </Stack>
      {error ? (
        error
      ) : matches.length === 0 ? (
        <EmptyState
          icon="search"
          title={items.length === 0 ? 'Nothing here yet' : 'No matches'}
          description={items.length === 0 ? emptyMessage : filteredEmptyMessage}
        />
      ) : (
        <RecordCardList>
          {visible.map((item) => (
            <Stack key={getKey(item)} minWidth="none">
              {renderCard(item)}
            </Stack>
          ))}
        </RecordCardList>
      )}
      {remaining > 0 ? (
        <Stack align="center">
          <Button variant="outline" size="lg" onClick={() => setShown((n) => n + PAGE_SIZE)}>
            Show {Math.min(PAGE_SIZE, remaining)} more ({remaining} left)
          </Button>
        </Stack>
      ) : null}
    </Stack>
  );
}
