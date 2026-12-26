'use client';

/**
 * @tier 3 — catalogs-scoped. The library: every skill and plugin in one list, under one search and
 * its filters. What could not be read is said over the rest.
 */

import type { ReactNode } from 'react';
import Link from 'next/link';
import { Button, EmptyState, Stack } from '@keelgate/hades';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { useLibraryContext } from '../_context/library-context';
import { isFiltered } from '../_types';
import type { NamedSource } from '../_utils/source-names';
import { LibraryFilters } from './library-filters';
import { LibraryList } from './library-list';
import { LibraryPagination } from './library-pagination';
import { LibrarySkeleton } from './library-skeleton';
import { LibraryFailures, LoadErrorAlert } from './load-error-alert';

export function Library({ sources }: { sources: NamedSource[] }) {
  const { page, status, error, retry } = useLibraryContext();
  return (
    <Stack gap="comfortable">
      <LibraryFilters sources={sources} />
      <LibraryFailures failures={page.failures} sources={sources} retry={retry} />
      {error ? (
        <LoadErrorAlert error={error} onRetry={retry} />
      ) : status === 'loading' && page.items.length === 0 ? (
        <LibrarySkeleton />
      ) : page.total === 0 ? (
        <NothingShown sources={sources} />
      ) : (
        <Stack gap="comfortable" aria-busy={status === 'loading'}>
          <LibraryList sources={sources} />
          <LibraryPagination />
        </Stack>
      )}
    </Stack>
  );
}

function NothingShown({ sources }: { sources: NamedSource[] }) {
  const { browse, page, clearFilters } = useLibraryContext();
  if (!isFiltered(browse)) {
    // Nothing was read, which the alert above says; an empty library would be a wrong guess.
    if (page.failures.some((f) => f.kind !== 'bundle')) return null;
    return (
      <EmptyState
        icon="box"
        title="Nothing in the library"
        description="The sources hold no skill or plugin."
        action={
          <Button asChild variant="outline" size="sm">
            <Link href={APP_ROUTES.catalogs.sources}>Manage sources</Link>
          </Button>
        }
      />
    );
  }
  const clear = (
    <Button variant="outline" size="sm" onClick={clearFilters}>
      Clear filters
    </Button>
  );
  // The source that was asked for did not load, which the alert above says.
  if (browse.source && page.failures.some((f) => f.source === browse.source)) return null;
  // The page counts every source it could read, so one in neither list is not there.
  const known = [...sources.map((s) => s.slug), ...Object.keys(page.sources)];
  if (browse.source && !known.includes(browse.source)) {
    return (
      <EmptyState
        icon="box"
        title="Source not found"
        description="No source matches this address."
        action={clear}
      />
    );
  }
  if (
    browse.show === 'favourites' &&
    !browse.search &&
    !browse.source &&
    browse.kind !== 'plugin'
  ) {
    return (
      <EmptyState
        icon="heart"
        title="No favourites"
        description="Press the heart of a skill to keep it here."
        action={clear}
      />
    );
  }
  return (
    <EmptyState
      icon="search"
      title="Nothing matches"
      description="Try a broader search, or clear the filters."
      action={clear}
    />
  );
}

/** The first step of an install with no source yet. `add` is left out for a person who may not add. */
export function EmptyLibrary({ add }: { add?: ReactNode }) {
  return (
    <EmptyState
      icon="box"
      title="Add your first skill or plugin"
      description={
        add
          ? 'Take one from a marketplace, a repository or a file. Then put it in a bundle and give the bundle to an agent.'
          : 'An admin adds them from a marketplace, a repository or a file.'
      }
      action={add}
    />
  );
}
