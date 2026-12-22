'use client';

import { useMemo, useState } from 'react';
import {
  Alert,
  Badge,
  Code,
  CopyButton,
  DataTable,
  EmptyState,
  Heading,
  Icon,
  Input,
  Stack,
  Text,
} from '@keelgate/hades';
import type { DataTableColumn } from '@keelgate/hades';
import {
  FilterChip,
  PageHeader,
  RecordCard,
  RecordCardList,
  ScopeChip,
  useIsDesktop,
} from '@keelgate/components';
import type { ScopeEntryWithUsage } from '../_types';
import { PolicyNote } from './policy-note';

interface VocabularyTabProps {
  initialScopes: ScopeEntryWithUsage[];
  initialError: string | null;
}

interface ScopeGroup {
  resourceType: string;
  scopes: ScopeEntryWithUsage[];
}

function groupScopes(scopes: ScopeEntryWithUsage[]): ScopeGroup[] {
  const map = new Map<string, ScopeEntryWithUsage[]>();
  for (const scope of scopes) {
    if (!map.has(scope.resource_type)) map.set(scope.resource_type, []);
    map.get(scope.resource_type)!.push(scope);
  }
  return Array.from(map.entries())
    .sort(([a], [b]) => a.localeCompare(b))
    .map(([resourceType, groupScopes]) => ({ resourceType, scopes: groupScopes }));
}

// ── Usage ───────────────────────────────────────────────────────────────────

function UsagePill({ count, label }: { count: number; label: string }) {
  return (
    <Badge variant={count > 0 ? 'elevated' : 'muted'} size="sm">
      {count} {label}
    </Badge>
  );
}

const noun = (count: number, one: string, many: string) => (count === 1 ? one : many);

// Every group is its own table, so the widths are declared once here and the splits agree.
const SCOPE_COLUMNS: DataTableColumn<ScopeEntryWithUsage>[] = [
  {
    id: 'scope',
    header: 'Scope',
    locked: true,
    gridWidth: 'minmax(0, 2fr)',
    minWidth: '14rem',
    cell: (scope) => (
      // The outer row lets the chip hug its text; the inner block gives it a width to truncate against.
      <Stack direction="horizontal" minWidth="none">
        <Stack align="stretch" minWidth="none" overflow="hidden">
          <ScopeChip scope={scope.scope} />
        </Stack>
      </Stack>
    ),
  },
  {
    id: 'description',
    header: 'Description',
    gridWidth: 'minmax(0, 2fr)',
    minWidth: '10rem',
    cell: (scope) => (
      <Text size="caption" color="muted">
        {scope.description || '—'}
      </Text>
    ),
  },
  {
    id: 'usage',
    header: 'Used in',
    align: 'right',
    gridWidth: '11rem',
    minWidth: '10rem',
    cell: (scope) => (
      <Stack direction="horizontal" align="center" justify="end" gap="tight">
        <UsagePill
          count={scope.grant_count}
          label={noun(scope.grant_count, 'grant', 'grants')}
        />
        <UsagePill count={scope.role_count} label={noun(scope.role_count, 'role', 'roles')} />
      </Stack>
    ),
  },
  {
    id: 'copy',
    header: '',
    pinEnd: true,
    locked: true,
    gridWidth: '3rem',
    cell: (scope) => <CopyButton value={scope.scope} label={`Copy ${scope.scope}`} />,
  },
];

export function VocabularyTab({ initialScopes, initialError }: VocabularyTabProps) {
  const isDesktop = useIsDesktop();
  const [search, setSearch] = useState('');
  const [activeFilter, setActiveFilter] = useState('all');

  const resourceTypes = useMemo(() => {
    const counts = new Map<string, number>();
    for (const s of initialScopes) {
      counts.set(s.resource_type, (counts.get(s.resource_type) ?? 0) + 1);
    }
    return Array.from(counts.entries()).sort(([a], [b]) => a.localeCompare(b));
  }, [initialScopes]);

  const filtered = useMemo(() => {
    let result = initialScopes;
    if (activeFilter !== 'all') {
      result = result.filter((s) => s.resource_type === activeFilter);
    }
    if (search) {
      const q = search.toLowerCase();
      result = result.filter(
        (s) =>
          s.scope.toLowerCase().includes(q) || (s.description?.toLowerCase().includes(q) ?? false),
      );
    }
    return result;
  }, [initialScopes, search, activeFilter]);

  const groups = useMemo(() => groupScopes(filtered), [filtered]);

  return (
    <Stack gap="comfortable">
      <PageHeader
        title="Vocabulary"
        description="Registered scope strings that grants and roles can reference."
      />

      <PolicyNote>
        <Text size="caption" color="muted">
          Scopes use the format <Code>resource:path:action</Code>. Sibling scopes are independent:{' '}
          <Code>mcp:github:read</Code> does not grant <Code>mcp:github:write</Code>
        </Text>
      </PolicyNote>

      {initialError && (
        <Alert variant="error">
          <Icon name="triangle-alert" color="status-error" />
          <Text size="caption" color="status-error">
            {initialError}
          </Text>
        </Alert>
      )}

      {/* Search */}
      <Stack asChild maxWidth={{ base: 'full', md: 'card' }}>
        <Input
          type="search"
          placeholder="Filter scopes..."
          aria-label="Filter scopes"
          value={search}
          onChange={(e) => setSearch(e.target.value)}
        />
      </Stack>

      {/* Filter chips */}
      <Stack direction="horizontal" align="center" justify="between" gap="snug" wrap>
        <Stack direction="horizontal" align="center" gap="snug" wrap>
          <FilterChip
            label="All"
            count={initialScopes.length}
            active={activeFilter === 'all'}
            onClick={() => setActiveFilter('all')}
          />
          {resourceTypes.map(([type, count]) => (
            <FilterChip
              key={type}
              label={type}
              count={count}
              mono
              active={activeFilter === type}
              onClick={() => setActiveFilter(type)}
            />
          ))}
        </Stack>
        <Text size="caption" color="subtle" tabular>
          {filtered.length} of {initialScopes.length} scopes
        </Text>
      </Stack>

      {/* One list per resource type */}
      {groups.length === 0 ? (
        search || activeFilter !== 'all' ? (
          <EmptyState
            icon="search"
            title="No matches"
            description="No scopes match your current filters. Try adjusting your search or selecting a different resource type."
          />
        ) : (
          <EmptyState
            icon="library"
            title="No scopes registered"
            description="Scopes are declared by services when they register their routes. Once a service registers its route→scope mappings, they will appear here."
          />
        )
      ) : (
        groups.map((group) => (
          <Stack key={group.resourceType} gap="snug">
            <Stack direction="horizontal" align="baseline" gap="snug">
              <Heading variant="label">
                <Text as="span" size="supporting" mono weight="strong">
                  {group.resourceType}
                </Text>
              </Heading>
              <Text size="caption" color="subtle" tabular>
                {group.scopes.length} {group.scopes.length === 1 ? 'scope' : 'scopes'}
              </Text>
            </Stack>

            {isDesktop ? (
              <DataTable
                data={group.scopes}
                columns={SCOPE_COLUMNS}
                getRowKey={(scope) => scope.scope}
                noun="scopes"
                columnToggle={false}
              />
            ) : (
              <RecordCardList>
                {group.scopes.map((scope) => (
                  <RecordCard
                    key={scope.scope}
                    title={scope.scope}
                    mono
                    subtitle={scope.description || undefined}
                    trailing={<CopyButton value={scope.scope} label={`Copy ${scope.scope}`} />}
                    fields={[
                      { label: 'Grants', value: scope.grant_count },
                      { label: 'Roles', value: scope.role_count },
                    ]}
                  />
                ))}
              </RecordCardList>
            )}
          </Stack>
        ))
      )}
    </Stack>
  );
}
