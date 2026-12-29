'use client';

/** @tier 3 — profile-scoped. What the person may do, and where it comes from. */
import { useState } from 'react';
import { useRouter } from 'next/navigation';
import { Alert, Button, DataTable, Icon, Input, Stack, Text } from '@keelgate/hades';
import type { DataTableColumn } from '@keelgate/hades';
import { useFitsTable } from '@keelgate/components';
import { loadErrorMessage } from '@keelgate/lib/load-error';
import { usePermissions } from '../../_components/permissions-provider';
import type { ScopesExplainResponse } from '../_types';
import { permissionRows, type PermissionRow, type PermissionSource } from './permission-rows';
import { Section, SectionTitle, Unavailable } from './section';

/** From this many rows on, the list has a search field. */
const SEARCH_FROM = 12;

export type Explain =
  { ok: true; data: ScopesExplainResponse } | { ok: false; status: number; message: string };

const BREAK = { overflowWrap: 'anywhere' } as const;

const sourceWords = (row: PermissionRow) => row.from.join(', ');

/** A grant has no name of its own; its id is in the tooltip. */
function From({ row }: { row: PermissionRow }) {
  return (
    <Text
      as="span"
      size="supporting"
      color="muted"
      style={BREAK}
      title={row.grantIds.length > 0 ? row.grantIds.join(', ') : undefined}
    >
      {sourceWords(row)}
    </Text>
  );
}

const COLUMNS: DataTableColumn<PermissionRow>[] = [
  {
    id: 'resource',
    header: 'Resource',
    gridWidth: 'minmax(0, 2fr)',
    minWidth: '14rem',
    wrap: true,
    cell: (row) => (
      <Text size="supporting" mono style={BREAK}>
        {row.resource}
      </Text>
    ),
  },
  {
    id: 'can',
    header: 'Can',
    gridWidth: 'minmax(0, 1fr)',
    minWidth: '9rem',
    wrap: true,
    cell: (row) => <Text size="supporting">{row.can}</Text>,
  },
  {
    id: 'from',
    header: 'From',
    gridWidth: 'minmax(0, 2fr)',
    minWidth: '14rem',
    wrap: true,
    cell: (row) => <From row={row} />,
  },
];

const matches = (row: PermissionRow, q: string) =>
  [row.resource, row.can, sourceWords(row)].join(' ').toLowerCase().includes(q);

/** The rows below the width a table needs. */
function Rows({ rows }: { rows: PermissionRow[] }) {
  return (
    <Stack gap="cozy">
      {rows.map((row) => (
        <Stack key={row.resource} gap="none" minWidth="none">
          <Text size="supporting" mono weight="emphasis" style={BREAK}>
            {row.resource}
          </Text>
          <Text size="supporting">{row.can}</Text>
          <From row={row} />
        </Stack>
      ))}
    </Stack>
  );
}

export function PermissionsSection({ explain }: { explain: Explain }) {
  const router = useRouter();
  // The session's own scopes stand in when the breakdown by role and grant cannot be read.
  const { scopes: cached } = usePermissions();
  const [query, setQuery] = useState('');
  const fitsTable = useFitsTable();

  const sources: PermissionSource[] = explain.ok
    ? [
        ...explain.data.from_roles.map((r) => ({ from: `Role ${r.role}`, scopes: r.scopes })),
        ...explain.data.from_grants.map((g) => ({
          from: 'Direct grant',
          scopes: g.scopes,
          id: g.grant_id,
        })),
      ]
    : [{ from: 'Source not known', scopes: cached }];
  const rows = permissionRows(sources);
  const q = query.trim().toLowerCase();
  const found = q ? rows.filter((r) => matches(r, q)) : rows;

  const notRead = !explain.ok && (
    <Unavailable>
      <Text size="supporting" color="muted">
        {loadErrorMessage(explain.status, 'roles and grants')}
      </Text>
      <Button variant="outline" size="sm" responsiveSize="lg" onClick={() => router.refresh()}>
        Try again
      </Button>
    </Unavailable>
  );

  if (fitsTable && rows.length > 0) {
    return (
      <Stack gap="snug">
        {notRead && <Alert variant="warning">{notRead}</Alert>}
        <DataTable
          plain
          data={rows}
          columns={COLUMNS}
          getRowKey={(row) => row.resource}
          noun="permissions"
          columnToggle={false}
          toolbarTitle={<SectionTitle>Permissions</SectionTitle>}
          filteredEmptyMessage="No permissions match"
          {...(rows.length >= SEARCH_FROM && {
            searchPlaceholder: 'Search permissions…',
            searchFn: matches,
          })}
        />
      </Stack>
    );
  }

  return (
    <Section title="Permissions">
      {notRead}
      {rows.length >= SEARCH_FROM && (
        <Input
          type="search"
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          placeholder="Search permissions…"
          aria-label="Search permissions"
          startAdornment={<Icon name="search" size="2xs" label="" />}
        />
      )}
      {rows.length === 0 ? (
        explain.ok && (
          <Text size="supporting" color="muted">
            You have no permissions yet. An admin of your tenant can add them.
          </Text>
        )
      ) : found.length === 0 ? (
        <Text size="supporting" color="muted">
          No permissions match.
        </Text>
      ) : (
        <Rows rows={found} />
      )}
    </Section>
  );
}
