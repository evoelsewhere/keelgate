'use client';

/**
 * @tier 3 · memory-scoped. The proposals that wait for a person, and the memories of repositories:
 * those that have some, then one repository's list. The URL's `repository` holds the open one.
 * Whoever may not read the memories of repositories gets the proposals alone.
 */

import { useState } from 'react';
import { useSearchParams } from 'next/navigation';
import {
  Button,
  DataTable,
  EmptyState,
  Heading,
  Icon,
  Stack,
  Text,
  type DataTableColumn,
} from '@keelgate/hades';
import { PageHeader, PermissionHint, useIsWide, useMinWidth } from '@keelgate/components';
import { DEFAULT_PAGE_SIZE, PAGE_SIZES } from '@keelgate/lib/pagination';
import { hasScopeCovering } from '@keelgate/lib/permissions';
import { ApiRoute } from '@keelgate/lib/routing/api-routes';
import { APP_ROUTES } from '@keelgate/lib/routing/routes';
import type { MemoryRepositoriesResponse, MemoryRepository } from '@keelgate/shared/api';
import { useHasScope, useSession } from '../../_components/permissions-provider';
import { ScopeGuard } from '../../_components/scope-guard';
import { useRead } from '../../agents/_hooks/use-read';
import { repositoryLabel } from '../_lib/memory-words';
import { DreamCard } from './dream-card';
import { MemoryEditor } from './memory-editor';
import { READ_REPOSITORIES } from './memory-guard';
import { MemoryList } from './memory-list';
import { WaitingOwners } from './waiting-owners';

const WRITE = 'agents:memories:write';

/** The history API changes only the query, which Next syncs into useSearchParams. Back returns to the list. */
const open = (href: string) => window.history.pushState(null, '', href);

const figure = (n: number) => (
  <Text size="supporting" color={n ? 'foreground' : 'subtle'} tabular>
    {n}
  </Text>
);

const COLUMNS: DataTableColumn<MemoryRepository>[] = [
  {
    id: 'repository',
    header: 'Repository',
    gridWidth: 'minmax(0, 1fr)',
    cell: (r) => (
      <Text size="supporting" truncate title={r.repository}>
        {repositoryLabel(r.repository)}
      </Text>
    ),
  },
  {
    id: 'waiting',
    header: 'Proposals',
    gridWidth: '7rem',
    align: 'right',
    cell: (r) => figure(r.waiting),
  },
  {
    id: 'active',
    header: 'In use',
    gridWidth: '6rem',
    align: 'right',
    cell: (r) => figure(r.active),
  },
];

/** On a phone the three columns are one: the name, then its counts in words. */
const STACKED_COLUMNS: DataTableColumn<MemoryRepository>[] = [
  {
    id: 'repository',
    header: 'Repository',
    gridWidth: 'minmax(0, 1fr)',
    wrap: true,
    cell: (r) => (
      <Stack gap="tight" minWidth="none">
        <Text size="supporting" style={{ overflowWrap: 'anywhere' }}>
          {repositoryLabel(r.repository)}
        </Text>
        <Text size="caption" color="muted" tabular>
          {r.waiting > 0 && `${r.waiting} waiting, `}
          {r.active} in use
        </Text>
      </Stack>
    ),
  },
];

function Repositories({ onAdd, canWrite }: { onAdd: () => void; canWrite: boolean }) {
  const { data, error, loading, retry } = useRead<MemoryRepositoriesResponse>(
    ApiRoute.memories.repositories(),
  );
  const wide = useIsWide();
  if (!loading && !data)
    return (
      <Stack role="alert">
        <EmptyState
          icon="triangle-alert"
          title="Repositories did not load"
          description={error ?? 'Something went wrong.'}
          action={
            <Button variant="outline" size="sm" onClick={retry}>
              Try again
            </Button>
          }
        />
      </Stack>
    );
  if (data && data.repositories.length === 0)
    return (
      <EmptyState
        icon="library"
        title="No repository has memories yet"
        description="A memory is a short note that later runs on a repository start with, so that they need not find it out again."
        action={
          canWrite && (
            <Button variant="outline" size="sm" onClick={onAdd}>
              <Icon name="plus" size="xs" />
              Add
            </Button>
          )
        }
      />
    );
  return (
    <DataTable
      data={data?.repositories ?? []}
      columns={wide ? COLUMNS : STACKED_COLUMNS}
      hideHeader={!wide}
      getRowKey={(r) => r.repository}
      columnToggle={false}
      noun="repositories"
      onRowClick={(r) => open(APP_ROUTES.memory.repository(r.repository))}
      rowLabel={(r) => `Open ${repositoryLabel(r.repository)}`}
      searchFn={(r, q) => r.repository.toLowerCase().includes(q.toLowerCase())}
      searchPlaceholder="Search repositories…"
      emptyMessage={loading ? 'Loading repositories…' : 'No repositories match this search.'}
      pagination={{ pageSizeOptions: PAGE_SIZES, defaultPageSize: DEFAULT_PAGE_SIZE }}
    />
  );
}

function Repository({ name }: { name: string }) {
  return (
    <Stack gap="comfortable" minWidth="none">
      <Stack direction="horizontal">
        <Button variant="ghost" size="sm" onClick={() => open(APP_ROUTES.memory.list)}>
          <Icon name="arrow-left" size="xs" />
          All repositories
        </Button>
      </Stack>
      <Stack style={{ overflowWrap: 'anywhere' }}>
        <Heading variant="subsection" asChild>
          <Stack role="heading" aria-level={2}>
            {repositoryLabel(name)}
          </Stack>
        </Heading>
      </Stack>
      <MemoryList
        // Another repository starts from nothing: no form and no message of the one before.
        key={name}
        owner={{ repository: name }}
        noun="this repository"
        permission={`the scope ${WRITE}`}
      />
    </Stack>
  );
}

/** Until the permissions are known the whole page shows, as `ScopeGuard` does. */
function useReadsRepositories(): boolean {
  const { scopes, loaded, unread } = useSession();
  return !loaded || unread === true || hasScopeCovering(scopes, READ_REPOSITORIES);
}

export function MemoryPage() {
  const repository = useSearchParams()?.get('repository') ?? '';
  const readsRepositories = useReadsRepositories();
  if (readsRepositories) return <RepositoriesPage repository={repository} />;
  if (repository) return <ScopeGuard scope={READ_REPOSITORIES}>{null}</ScopeGuard>;
  return (
    <Stack gap="comfortable">
      <PageHeader
        title="Memory"
        description="Short notes that later runs of an agent start with."
        about="An agent's memories are on its page, under Memory. Here are the agents with proposals that wait for a person."
      />
      <WaitingOwners alone />
    </Stack>
  );
}

function RepositoriesPage({ repository }: { repository: string }) {
  const canWrite = useHasScope(WRITE);
  const [adding, setAdding] = useState(false);
  const beside = useMinWidth(1280);
  return (
    <Stack gap="comfortable">
      <PageHeader
        title="Memory"
        description="Short notes that runs on a repository start with."
        about="A run gets the memories in use of the repositories it knows from its start, when its agent may read them. An agent has memories of its own too: they are on the agent's page, under Memory."
        {...(!repository && {
          primaryAction: (
            <PermissionHint allowed={canWrite} action="write the memories of repositories">
              <Button disabled={!canWrite} onClick={() => setAdding(true)}>
                <Icon name="plus" size="xs" />
                Add memory
              </Button>
            </PermissionHint>
          ),
        })}
      />
      {repository ? (
        <Repository name={repository} />
      ) : (
        <Stack
          direction={beside ? 'horizontal' : 'vertical'}
          {...(beside && { align: 'start' as const })}
          gap="loose"
          minWidth="none"
        >
          <Stack grow gap="loose" minWidth="none">
            <WaitingOwners alone={false} />
            <Repositories canWrite={canWrite} onAdd={() => setAdding(true)} />
          </Stack>
          <Stack minWidth="none" {...(beside && { shrink: false, style: { width: '19rem' } })}>
            <DreamCard />
          </Stack>
        </Stack>
      )}
      {adding && (
        <MemoryEditor
          owner={null}
          onClose={() => setAdding(false)}
          onSaved={(m) => {
            setAdding(false);
            open(APP_ROUTES.memory.repository(m.repository ?? ''));
          }}
        />
      )}
    </Stack>
  );
}
