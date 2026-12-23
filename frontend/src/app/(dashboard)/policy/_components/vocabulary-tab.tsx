'use client';

/**
 * @tier 3 — policy-scoped. Every scope that grants and roles can use, under the resource it acts
 * on: one table with a row per resource, and rows below the width a table needs.
 */

import { useState } from 'react';
import {
  Card,
  Code,
  CopyButton,
  DataTable,
  EmptyState,
  Icon,
  Input,
  SegmentedControl,
  Stack,
  Text,
  type DataTableColumn,
} from '@keelgate/hades';
import { PageHeader, RecordCardList, ScrollRow, useFitsTable } from '@keelgate/components';
import type { ScopeEntryWithUsage } from '../_types';
import { DidNotLoad } from './did-not-load';

export const VOCABULARY_DESCRIPTION = 'The scopes that grants and roles can use.';

const ABOUT = (
  <Stack gap="snug">
    <Text size="supporting">
      A scope reads <Code>resource:path:action</Code>, such as <Code>mcp:github:read</Code>.
      Services declare their scopes when they register their routes.
    </Text>
    <Text size="supporting">
      Scopes side by side are independent: <Code>mcp:github:read</Code> does not grant{' '}
      <Code>mcp:github:write</Code>.
    </Text>
  </Stack>
);

interface VocabularyTabProps {
  initialScopes: ScopeEntryWithUsage[];
  initialError: string | null;
}

/** A row of the table: a resource's heading, or one of its scopes. */
type Row =
  { kind: 'resource'; resource: string; count: number } | ({ kind: 'scope' } & ScopeEntryWithUsage);

/** A scope is a single token: it may break anywhere. */
const BREAK = { overflowWrap: 'anywhere' } as const;

const plural = (n: number, noun: string) => `${n} ${noun}${n === 1 ? '' : 's'}`;

/** "6 grants, 3 roles". */
function usedIn({ grant_count, role_count }: ScopeEntryWithUsage): string {
  const parts = [
    grant_count > 0 ? plural(grant_count, 'grant') : null,
    role_count > 0 ? plural(role_count, 'role') : null,
  ].filter(Boolean);
  return parts.length > 0 ? parts.join(', ') : 'Not used';
}

/** The scopes under their resources, both in alphabetical order. */
function byResource(scopes: ScopeEntryWithUsage[]) {
  const groups = new Map<string, ScopeEntryWithUsage[]>();
  for (const scope of [...scopes].sort((a, b) => a.scope.localeCompare(b.scope))) {
    groups.set(scope.resource_type, [...(groups.get(scope.resource_type) ?? []), scope]);
  }
  return [...groups].sort(([a], [b]) => a.localeCompare(b));
}

function ResourceName({ resource, count }: { resource: string; count: number }) {
  return (
    <Stack direction="horizontal" align="baseline" gap="snug" minWidth="none">
      <Text as="span" size="supporting" mono weight="strong" role="heading" aria-level={2}>
        {resource}
      </Text>
      <Text as="span" size="caption" color="subtle" tabular>
        {plural(count, 'scope')}
      </Text>
    </Stack>
  );
}

const COLUMNS: DataTableColumn<Row>[] = [
  {
    id: 'scope',
    header: 'Scope',
    locked: true,
    gridWidth: 'minmax(0, 1fr)',
    minWidth: '16rem',
    wrap: true,
    cell: (row) =>
      row.kind === 'resource' ? (
        <ResourceName resource={row.resource} count={row.count} />
      ) : (
        <Text size="caption" mono style={BREAK}>
          {row.scope}
        </Text>
      ),
  },
  {
    id: 'description',
    header: 'Description',
    gridWidth: 'minmax(0, 1.5fr)',
    minWidth: '14rem',
    wrap: true,
    cell: (row) =>
      row.kind === 'scope' && (
        <Text size="supporting" color="muted">
          {row.description || 'No description'}
        </Text>
      ),
  },
  {
    id: 'used',
    header: 'Used in',
    gridWidth: '11rem',
    minWidth: '10rem',
    cell: (row) =>
      row.kind === 'scope' && (
        <Text
          size="supporting"
          color={row.grant_count + row.role_count > 0 ? 'foreground' : 'subtle'}
        >
          {usedIn(row)}
        </Text>
      ),
  },
  {
    id: 'copy',
    header: '',
    pinEnd: true,
    locked: true,
    gridWidth: '3rem',
    cell: (row) =>
      row.kind === 'scope' && <CopyButton value={row.scope} label={`Copy ${row.scope}`} />,
  },
];

export function VocabularyTab({ initialScopes, initialError }: VocabularyTabProps) {
  const fits = useFitsTable();
  const [search, setSearch] = useState('');
  const [resource, setResource] = useState('all');

  const resources = byResource(initialScopes);
  const q = search.trim().toLowerCase();
  const found = initialScopes.filter(
    (s) =>
      (resource === 'all' || s.resource_type === resource) &&
      (!q || [s.scope, s.description ?? ''].some((v) => v.toLowerCase().includes(q))),
  );
  const groups = byResource(found);
  const narrowed = q !== '' || resource !== 'all';
  const clear = () => {
    setSearch('');
    setResource('all');
  };

  const filters = (
    <SegmentedControl
      aria-label="Filter by resource"
      value={resource}
      onChange={setResource}
      options={[
        { value: 'all', label: 'All', count: initialScopes.length },
        ...resources.map(([name, scopes]) => ({
          value: name,
          label: name,
          count: scopes.length,
          mono: true,
        })),
      ]}
    />
  );
  const shownOf = `${found.length} of ${plural(initialScopes.length, 'scope')}`;

  return (
    <Stack gap="comfortable">
      <PageHeader title="Vocabulary" description={VOCABULARY_DESCRIPTION} about={ABOUT} />

      {initialError !== null ? (
        <DidNotLoad title="Vocabulary did not load" description={initialError} />
      ) : initialScopes.length === 0 ? (
        <Card>
          <EmptyState
            bare
            icon="library"
            title="No scopes yet"
            description="Services declare their scopes when they register their routes."
          />
        </Card>
      ) : fits ? (
        <DataTable
          data={groups.flatMap(([name, scopes]): Row[] => [
            { kind: 'resource', resource: name, count: scopes.length },
            ...scopes.map((s): Row => ({ kind: 'scope', ...s })),
          ])}
          columns={COLUMNS}
          getRowKey={(row) => (row.kind === 'resource' ? `resource:${row.resource}` : row.scope)}
          noun="scopes"
          columnToggle={false}
          searchPlaceholder="Search scopes…"
          searchQuery={search}
          onSearchChange={setSearch}
          quickFilters={
            <Stack direction="horizontal" align="center" gap="cozy" minWidth="none">
              <ScrollRow>{filters}</ScrollRow>
              <Text as="span" size="caption" color="subtle" tabular>
                {shownOf}
              </Text>
            </Stack>
          }
          filtered={narrowed}
          onClearFilters={clear}
          filteredEmptyMessage="No scopes match"
        />
      ) : (
        <Stack gap="cozy">
          <Input
            type="search"
            placeholder="Search scopes…"
            aria-label="Search scopes"
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            startAdornment={<Icon name="search" size="2xs" label="" />}
          />
          <ScrollRow>{filters}</ScrollRow>
          <Text size="caption" color="subtle" tabular>
            {shownOf}
          </Text>
          {groups.length === 0 ? (
            <EmptyState
              icon="search-x"
              title="No scopes match"
              description="Try a different search or resource."
            />
          ) : (
            <Stack gap="comfortable">
              {groups.map(([name, scopes]) => (
                <Stack key={name} gap="snug" minWidth="none">
                  <ResourceName resource={name} count={scopes.length} />
                  <RecordCardList>
                    {scopes.map((scope) => (
                      // A row of its own: the scope is the identifier and has to read whole.
                      <Stack
                        key={scope.scope}
                        direction="horizontal"
                        align="start"
                        gap="snug"
                        paddingInline="comfortable"
                        paddingBlock="cozy"
                        minWidth="none"
                      >
                        <Stack grow gap="tight" minWidth="none">
                          <Text size="caption" mono weight="emphasis" style={BREAK}>
                            {scope.scope}
                          </Text>
                          {scope.description && (
                            <Text size="caption" color="muted">
                              {scope.description}
                            </Text>
                          )}
                          <Text size="caption" color="subtle">
                            {usedIn(scope)}
                          </Text>
                        </Stack>
                        <CopyButton value={scope.scope} label={`Copy ${scope.scope}`} />
                      </Stack>
                    ))}
                  </RecordCardList>
                </Stack>
              ))}
            </Stack>
          )}
        </Stack>
      )}
    </Stack>
  );
}
