'use client';

/**
 * @tier 3 — triggers-scoped. The form of a trigger or delivery table too narrow for its columns (see `useIsWide`): a toolbar
 * (search, the caller's filters and actions) over one card of `RecordCard` rows, that reveals ten at a
 * time. Promote to src/components/ if a second feature needs the same toolbar-plus-cards shell.
 *
 * It owns the search text and the reveal count, which is what the table's own toolbar and pager
 * do on a desktop, and shows the same empty message the table would. A change of the caller's
 * filters goes in `resetKey`, never in a `key`, which would drop the focus and the search text.
 */

import { useMemo, useState } from 'react';
import type { ReactNode } from 'react';
import { Button, EmptyState, Icon, Input, Stack, Text } from '@keelgate/hades';
import type { IconName } from '@keelgate/hades';
import { RecordCardList } from '@keelgate/components';
import { nounFor } from '@keelgate/utils/format';

/** How many cards show before "Show more". */
const PAGE = 10;

/** A server feed behind the list: more cards exist than the ones already loaded. */
export interface RecordCardMore {
  hasMore?: boolean | undefined;
  loadingMore?: boolean | undefined;
  onLoadMore?: (() => void) | undefined;
}

interface RecordCardViewProps<T> {
  items: T[];
  getKey: (item: T) => string;
  renderCard: (item: T) => ReactNode;
  /** Plural noun for the count line and the search label, e.g. `triggers`. */
  noun: string;
  searchFn: (item: T, query: string) => boolean;
  searchPlaceholder: string;
  /** What the list says when there are no rows at all. */
  emptyMessage: string;
  /** The sentence under it. */
  emptyDescription?: string;
  /** Shown in place of the rows, under the toolbar: the feed is loading, failed or empty. */
  bodyState?: ReactNode;
  /** A change of the caller's filters: the list goes back to its first ten. */
  resetKey?: string;
  emptyIcon: IconName;
  /** Filters, rendered under the search box. */
  quickFilters?: ReactNode;
  /** Actions such as New trigger, rendered beside the filters. */
  toolbarActions?: ReactNode;
  /** A filter the caller holds is narrowing the items. */
  filtered?: boolean;
  /** What the list says when a caller's filter leaves nothing. */
  filteredEmptyMessage?: string;
  /** Clears the caller's filters. "Clear filters" calls it after clearing the search. */
  onClearFilters?: () => void;
  more?: RecordCardMore;
}

export function RecordCardView<T>({
  items,
  getKey,
  renderCard,
  noun,
  searchFn,
  searchPlaceholder,
  emptyMessage,
  emptyIcon,
  emptyDescription = 'Nothing to show here yet.',
  bodyState,
  resetKey = '',
  quickFilters,
  toolbarActions,
  filtered = false,
  filteredEmptyMessage = 'Nothing matches',
  onClearFilters,
  more,
}: RecordCardViewProps<T>) {
  const [query, setQuery] = useState('');
  const [shown, setShown] = useState(PAGE);
  const [shownFor, setShownFor] = useState(resetKey);
  if (shownFor !== resetKey) {
    setShownFor(resetKey);
    setShown(PAGE);
  }

  const matches = useMemo(() => {
    const q = query.trim().toLowerCase();
    return q === '' ? items : items.filter((item) => searchFn(item, q));
  }, [items, query, searchFn]);
  const visible = matches.slice(0, shown);
  const hidden = matches.length - visible.length;
  const canLoadServerPage = hidden === 0 && more?.hasMore === true && more.onLoadMore !== undefined;
  const clearButton = (
    <Button
      variant="outline"
      size="sm"
      onClick={() => {
        setQuery('');
        setShown(PAGE);
        onClearFilters?.();
      }}
    >
      Clear filters
    </Button>
  );

  return (
    <Stack gap="snug">
      <Input
        type="search"
        aria-label={searchPlaceholder}
        placeholder={searchPlaceholder}
        value={query}
        onChange={(e) => {
          setQuery(e.target.value);
          setShown(PAGE);
        }}
        startAdornment={<Icon name="search" size="2xs" color="subtle" />}
      />
      {(quickFilters !== undefined || toolbarActions !== undefined) && (
        <Stack direction="horizontal" wrap align="center" gap="snug">
          {quickFilters}
          {toolbarActions}
        </Stack>
      )}

      {bodyState !== undefined ? (
        bodyState
      ) : items.length === 0 && filtered ? (
        <EmptyState
          icon="search-x"
          title={filteredEmptyMessage}
          description="Try a different filter."
          action={onClearFilters === undefined ? undefined : clearButton}
        />
      ) : items.length === 0 ? (
        <EmptyState
          icon={emptyIcon}
          title={emptyMessage.replace(/\.$/, '')}
          description={emptyDescription}
        />
      ) : matches.length === 0 ? (
        <EmptyState
          icon="search"
          title="No matches"
          description={`No ${more?.hasMore === true ? 'loaded ' : ''}${noun} match "${query.trim()}".`}
          action={clearButton}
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

      {bodyState === undefined && matches.length > 0 && (
        <Stack direction="horizontal" align="center" justify="between" gap="snug">
          <Text size="caption" color="subtle">
            Showing {visible.length} of {matches.length}
            {more?.hasMore === true ? '+' : ''}{' '}
            {nounFor(more?.hasMore === true ? 2 : matches.length, noun)}
          </Text>
          {hidden > 0 ? (
            <Button variant="outline" size="lg" onClick={() => setShown((n) => n + PAGE)}>
              Show more
            </Button>
          ) : (
            canLoadServerPage && (
              <Button
                variant="outline"
                size="lg"
                disabled={more?.loadingMore === true}
                onClick={more?.onLoadMore}
              >
                {more?.loadingMore === true ? 'Loading…' : 'Load older'}
              </Button>
            )
          )}
        </Stack>
      )}
    </Stack>
  );
}
