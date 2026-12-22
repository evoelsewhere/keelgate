'use client';

/**
 * @tier 3 — triggers-scoped. The form of a trigger or delivery table too narrow for its columns (see `useIsWide`): a toolbar
 * (search, the caller's filters and actions) over `RecordCard`s, one column on a phone and two on a tablet, that reveals ten at a
 * time. Promote to src/components/ if a second feature needs the same toolbar-plus-cards shell.
 *
 * It owns the search text and the reveal count, which is what the table's own toolbar and pager
 * do on a desktop, and shows the same empty message the table would.
 */

import { useMemo, useState } from 'react';
import type { ReactNode } from 'react';
import { Button, EmptyState, Grid, Icon, Input, Stack, Text } from '@keelgate/hades';
import type { IconName } from '@keelgate/hades';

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
  emptyIcon: IconName;
  /** Filters, rendered under the search box. */
  quickFilters?: ReactNode;
  /** Actions such as New trigger, rendered beside the filters. */
  toolbarActions?: ReactNode;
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
  quickFilters,
  toolbarActions,
  more,
}: RecordCardViewProps<T>) {
  const [query, setQuery] = useState('');
  const [shown, setShown] = useState(PAGE);

  const matches = useMemo(() => {
    const q = query.trim().toLowerCase();
    return q === '' ? items : items.filter((item) => searchFn(item, q));
  }, [items, query, searchFn]);
  const visible = matches.slice(0, shown);
  const hidden = matches.length - visible.length;
  const canLoadServerPage = hidden === 0 && more?.hasMore === true && more.onLoadMore !== undefined;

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

      {items.length === 0 ? (
        <EmptyState icon={emptyIcon} title={emptyMessage} description="Nothing to show here yet." />
      ) : matches.length === 0 ? (
        <EmptyState
          icon="search"
          title="No matches"
          description={`No ${noun} match "${query.trim()}".`}
        />
      ) : (
        // One column on a phone, two on a tablet, where a six-column table would not fit.
        <Grid cols={{ base: 1, md: 2 }} gap="snug">
          {visible.map((item) => (
            <Stack key={getKey(item)} minWidth="none">
              {renderCard(item)}
            </Stack>
          ))}
        </Grid>
      )}

      {matches.length > 0 && (
        <Stack direction="horizontal" align="center" justify="between" gap="snug">
          <Text size="caption" color="subtle">
            Showing {visible.length} of {matches.length}
            {more?.hasMore === true ? '+' : ''} {noun}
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
