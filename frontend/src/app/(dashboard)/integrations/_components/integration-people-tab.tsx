'use client';

/** @tier 3 — integrations-scoped. Every member and the outside account linked to them. */

import { useMemo } from 'react';
import {
  Button,
  DataTable,
  EmptyState,
  Icon,
  Input,
  SegmentedControl,
  Skeleton,
  Stack,
  Text,
} from '@keelgate/hades';
import type { DataTableColumn } from '@keelgate/hades';
import {
  PROVIDER_LABEL,
  RecordCard,
  RecordCardList,
  ScrollRow,
  TimeAgo,
  useFitsTable,
} from '@keelgate/components';
import { loadErrorMessage } from '@keelgate/lib/load-error';
import type { IntegrationMember, IntegrationProvider } from '@keelgate/shared/api';
import { useIntegrationPeople } from '../_hooks/use-integration-people';
import type { IntegrationPeopleState } from '../_hooks/use-integration-people';
import { PEOPLE_PAGE_SIZES } from '../_types';

/** A GitHub login is a code to copy; a Slack account shows a person's name. */
const isLogin = (provider: IntegrationProvider) => provider === 'github';

function memberColumns(provider: IntegrationProvider): DataTableColumn<IntegrationMember>[] {
  return [
    {
      id: 'person',
      header: 'Person',
      locked: true,
      gridWidth: 'minmax(0, 1fr)',
      minWidth: '11rem',
      cell: (m) => (
        <Text size="supporting" weight="emphasis" truncate title={m.display_name}>
          {m.display_name}
        </Text>
      ),
    },
    {
      id: 'account',
      header: `${PROVIDER_LABEL[provider]} account`,
      locked: true,
      gridWidth: 'minmax(0, 1fr)',
      minWidth: '9rem',
      cell: (m) =>
        m.method === null ? (
          <Text size="supporting" color="subtle">
            Not linked
          </Text>
        ) : (
          <Text size="supporting" mono={isLogin(provider)} truncate title={m.external_display_name}>
            {m.external_display_name}
          </Text>
        ),
    },
    {
      id: 'linked',
      header: 'Linked',
      locked: true,
      align: 'right',
      gridWidth: '8rem',
      minWidth: '6rem',
      cell: (m) =>
        m.method === null || !m.linked_at ? null : (
          <Text size="supporting" color="muted">
            <TimeAgo at={m.linked_at} />
            {m.method === 'email' ? ' by email' : ''}
          </Text>
        ),
    },
  ];
}

/** Identity filters by one link state, or none. */
function LinkFilterControl({ people }: { people: IntegrationPeopleState }) {
  return (
    <SegmentedControl
      aria-label="Filter by link state"
      value={people.filter}
      onChange={(v) => people.setFilter(v as IntegrationPeopleState['filter'])}
      options={[
        { value: '', label: 'All' },
        { value: 'linked', label: 'Linked' },
        { value: 'not_linked', label: 'Not linked' },
      ]}
    />
  );
}

interface IntegrationPeopleTabProps {
  name: string;
  provider: IntegrationProvider;
}

/** Reads the members itself: a page that does not show the table asks for none. */
export function IntegrationPeopleTab({ name, provider }: IntegrationPeopleTabProps) {
  const fitsTable = useFitsTable();
  const people = useIntegrationPeople(name);
  const { counts, error } = people;
  const columns = useMemo(() => memberColumns(provider), [provider]);

  if (error?.status === 403) {
    return (
      <Text size="supporting" color="muted">
        You cannot see who is linked. Ask an admin for access.
      </Text>
    );
  }

  if (!fitsTable) {
    return <PeopleCards people={people} provider={provider} />;
  }

  return (
    <DataTable
      data={people.members}
      columns={columns}
      getRowKey={(m) => m.id}
      noun="people"
      columnToggle={false}
      pagination={{
        pageSizeOptions: PEOPLE_PAGE_SIZES,
        defaultPageSize: 10,
        hasMore: people.hasMore,
        onLoadMore: people.loadMore,
        loadingMore: people.loadingMore,
      }}
      toolbarTitle={
        <Stack direction="horizontal" align="baseline" gap="snug">
          <Text size="supporting" weight="emphasis">
            People
          </Text>
          {counts && (
            <Text as="span" size="caption" color="subtle" tabular>
              {counts.linked} of {counts.everyone} linked
            </Text>
          )}
        </Stack>
      }
      quickFilters={<LinkFilterControl people={people} />}
      searchPlaceholder="Search people…"
      searchQuery={people.search}
      onSearchChange={people.setSearch}
      emptyMessage="No people."
      filtered={people.filter !== ''}
      onClearFilters={() => people.setFilter('')}
      filteredEmptyMessage="No people match"
      error={
        error && (
          <Text size="supporting" color="status-error" align="center">
            {loadErrorMessage(error.status, 'people')}
          </Text>
        )
      }
      bodyState={people.loading ? <Skeleton shape="block" width="full" size="xl" /> : undefined}
    />
  );
}

/** The People table's narrow form: server-side search and filter above one card per person. */
function PeopleCards({
  people,
  provider,
}: {
  people: IntegrationPeopleState;
  provider: IntegrationProvider;
}) {
  const { counts, error, members } = people;
  return (
    <Stack gap="cozy" data-slot="people-cards">
      <Stack direction="horizontal" align="baseline" gap="snug" wrap>
        <Text size="supporting" weight="emphasis">
          People
        </Text>
        {counts && (
          <Text as="span" size="caption" color="subtle" tabular>
            {counts.linked} of {counts.everyone} linked
          </Text>
        )}
      </Stack>
      <Input
        type="search"
        value={people.search}
        onChange={(e) => people.setSearch(e.target.value)}
        placeholder="Search people…"
        aria-label="Search people"
        startAdornment={<Icon name="search" size="2xs" label="" />}
      />
      <ScrollRow>
        <LinkFilterControl people={people} />
      </ScrollRow>
      {error ? (
        <Text size="supporting" color="status-error" align="center">
          {loadErrorMessage(error.status, 'people')}
        </Text>
      ) : people.loading ? (
        <Skeleton shape="block" width="full" size="xl" />
      ) : members.length === 0 ? (
        <EmptyState
          icon="users"
          title={people.search || people.filter ? 'No matches' : 'No people'}
          description={
            people.search || people.filter
              ? 'No people match your search or filter.'
              : 'Nobody is in this tenant yet.'
          }
        />
      ) : (
        <Stack gap="snug">
          <RecordCardList>
            {members.map((m) => (
              <RecordCard
                key={m.id}
                title={m.display_name}
                subtitle={
                  m.method === null ? (
                    <Text size="caption" color="subtle">
                      Not linked
                    </Text>
                  ) : (
                    <Text
                      size="caption"
                      color="muted"
                      mono={isLogin(provider)}
                      truncate
                      title={m.external_display_name}
                    >
                      {m.external_display_name}
                    </Text>
                  )
                }
                trailing={
                  m.method === null || !m.linked_at ? undefined : (
                    <Text size="caption" color="muted">
                      <TimeAgo at={m.linked_at} />
                      {m.method === 'email' ? ' by email' : ''}
                    </Text>
                  )
                }
              />
            ))}
          </RecordCardList>
          {people.hasMore && (
            <Button
              variant="outline"
              responsiveSize="lg"
              onClick={people.loadMore}
              disabled={people.loadingMore}
            >
              {people.loadingMore ? 'Loading…' : 'Show more'}
            </Button>
          )}
        </Stack>
      )}
    </Stack>
  );
}
