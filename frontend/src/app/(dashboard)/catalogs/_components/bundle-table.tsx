'use client';

/** @tier 3 — catalogs-scoped. The Bundles tab: one row per bundle with what it holds, its agents and last change. */

import { useRouter } from 'next/navigation';
import { DataTable, EmptyState, Stack, Text } from '@keelgate/hades';
import type { DataTableColumn } from '@keelgate/hades';
import {
  ManagedInGitBadge,
  RecordCard,
  RecordList,
  TimeAgo,
  useFitsTable,
} from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { plural } from '@keelgate/utils';
import { useBundlesContext } from '../_context/bundles-context';
import { isDeclared, type BundleRow } from '../_types';
import { itemCount, itemNames } from './bundle-items';
import { LoadErrorAlert } from './load-error-alert';

/** Items named before the rest are only in the tooltip. */
const NAMED_ITEMS = 2;

/** "1 plugin, 4 skills" over the first two names. */
function Holds({ bundle }: { bundle: BundleRow }) {
  const all = itemNames(bundle);
  const names = all.slice(0, NAMED_ITEMS).join(', ');
  return (
    <Stack gap="tight" minWidth="none">
      <Text size="supporting" tabular>
        {itemCount(bundle)}
      </Text>
      {names && (
        <Text size="caption" color="muted" truncate title={all.join(', ')}>
          {names}
        </Text>
      )}
    </Stack>
  );
}

/** "2 agents" over their names. */
function Agents({ bundle }: { bundle: BundleRow }) {
  const { agentCount, agents } = bundle;
  if (agentCount === null || agentCount === 0) {
    return (
      <Text size="caption" color="subtle">
        {agentCount === null ? 'Unknown' : 'Not used yet'}
      </Text>
    );
  }
  const names = agents?.map((a) => a.name).join(', ');
  return (
    <Stack gap="tight" minWidth="none">
      <Text size="supporting" tabular>
        {plural(agentCount, 'agent', 'agents')}
      </Text>
      {names && (
        <Text size="caption" color="muted" truncate title={names}>
          {names}
        </Text>
      )}
    </Stack>
  );
}

const columns: DataTableColumn<BundleRow>[] = [
  {
    id: 'name',
    header: 'Bundle',
    gridWidth: 'minmax(0, 1.4fr)',
    minWidth: '12rem',
    locked: true,
    sortable: true,
    sortAccessor: (b) => b.name,
    cell: (b) => (
      <Stack gap="tight" minWidth="none">
        <Text as="span" size="supporting" weight="emphasis" truncate title={b.name}>
          {b.name}
        </Text>
        {/* The badge leads the second line, so the name keeps the row's full width. */}
        {(isDeclared(b) || b.description) && (
          <Stack direction="horizontal" align="center" gap="snug" minWidth="none">
            {isDeclared(b) && (
              <Stack style={{ flexShrink: 0 }}>
                <ManagedInGitBadge />
              </Stack>
            )}
            {b.description && (
              <Text as="span" size="caption" color="muted" truncate title={b.description}>
                {b.description}
              </Text>
            )}
          </Stack>
        )}
      </Stack>
    ),
  },
  {
    id: 'holds',
    header: 'Holds',
    gridWidth: 'minmax(0, 1fr)',
    minWidth: '12rem',
    locked: true,
    cell: (b) => <Holds bundle={b} />,
  },
  {
    id: 'agents',
    header: 'Agents',
    gridWidth: 'minmax(0, 1fr)',
    minWidth: '10rem',
    sortable: true,
    // An unknown count, when the agents could not be read, sorts below every known one.
    sortAccessor: (b) => b.agentCount ?? -1,
    cell: (b) => <Agents bundle={b} />,
  },
  {
    id: 'updated',
    header: 'Updated',
    gridWidth: '7rem',
    align: 'right',
    cell: (b) => (
      <Text as="span" size="caption" color="muted" tabular>
        <TimeAgo at={b.updatedAt} />
      </Text>
    ),
  },
];

const matches = (b: BundleRow, query: string) => {
  const q = query.toLowerCase();
  return [b.name, b.description, ...itemNames(b)].some((v) => v.toLowerCase().includes(q));
};

/** `newBundle` is the New bundle button, left out for a caller who cannot create bundles. */
export function BundleTable({ newBundle }: { newBundle?: React.ReactNode }) {
  const { bundles, status, error, retry } = useBundlesContext();
  const router = useRouter();
  const wide = useFitsTable();
  const open = (b: BundleRow) => router.push(APP_ROUTES.catalogs.bundle(b.slug));

  if (error) {
    return <LoadErrorAlert error={error} onRetry={retry} retrying={status === 'loading'} />;
  }
  if (!bundles.length) {
    return (
      <EmptyState
        icon="library"
        title="No bundles yet"
        description="Group plugins and skills into a bundle, then give the bundle to an agent."
        action={newBundle}
      />
    );
  }
  if (!wide) {
    return (
      <RecordList
        data={bundles}
        getRowKey={(b) => b.slug}
        sortBy={(b) => b.name}
        noun="bundles"
        searchPlaceholder="Search bundles"
        searchFn={matches}
        filteredEmptyMessage="No bundles match."
        renderItem={(b) => (
          <RecordCard
            title={b.name}
            subtitle={
              <Stack gap="snug" minWidth="none">
                {isDeclared(b) && (
                  // In its own row, so the badge is as wide as its words.
                  <Stack direction="horizontal">
                    <ManagedInGitBadge />
                  </Stack>
                )}
                {b.description && (
                  <Text size="caption" color="muted" truncate title={b.description}>
                    {b.description}
                  </Text>
                )}
                {/* Two pairs of lines that look alike, so they stand a little apart. */}
                <Stack gap="cozy" minWidth="none">
                  <Holds bundle={b} />
                  <Agents bundle={b} />
                </Stack>
              </Stack>
            }
            onClick={() => open(b)}
            label={`Open ${b.name}`}
          />
        )}
      />
    );
  }
  return (
    <DataTable
      data={bundles}
      columns={columns}
      getRowKey={(b) => b.slug}
      onRowClick={open}
      rowLabel={(b) => `Open ${b.name}`}
      searchFn={matches}
      searchPlaceholder="Search bundles"
      filteredEmptyMessage="No bundles match."
      noun="bundles"
      columnToggle={false}
      defaultSortId="name"
    />
  );
}
