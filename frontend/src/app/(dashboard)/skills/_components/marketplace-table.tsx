'use client';

/** @tier 3 — skills-scoped. The Marketplaces tab: one row per Marketplace with its source. */

import { useState } from 'react';
import { Badge, Button, DataTable, EmptyState, Stack, Text } from '@keelgate/hades';
import type { DataTableColumn } from '@keelgate/hades';
import { ManagedInGitBadge, RecordCard, RecordList, useFitsTable } from '@keelgate/components';
import type { Marketplace } from '@keelgate/shared/api';
import { isDeclared } from '../_types';
import { MarketplaceDeleteDialog } from './marketplace-delete-dialog';
import { MarketplaceForm } from './marketplace-form';
import { plural } from './skill-format';

/** A console Marketplace in conflict shares its slug or repository with a declared one. */
const rowKey = (m: Marketplace) => `${m.source}:${m.slug}`;

const skillCount = (m: Marketplace) =>
  m.conflict
    ? 'Not served'
    : m.skillCount === null
      ? 'Not read yet'
      : plural(m.skillCount, 'skill');

const matches = (m: Marketplace, query: string) =>
  [m.slug, m.repository].some((v) => v.toLowerCase().includes(query.toLowerCase()));

function SourceNote({ marketplace }: { marketplace: Marketplace }) {
  if (isDeclared(marketplace)) return <ManagedInGitBadge />;
  if (marketplace.conflict) {
    return (
      <Text size="caption" color="status-error">
        {marketplace.conflict}
      </Text>
    );
  }
  return (
    <Text size="caption" color="muted">
      Added here, through {marketplace.integration}
    </Text>
  );
}

interface RowActionsProps {
  marketplace: Marketplace;
  onEdit: (m: Marketplace) => void;
  onDelete: (m: Marketplace) => void;
}

function RowActions({ marketplace, onEdit, onDelete }: RowActionsProps) {
  if (isDeclared(marketplace)) return null;
  return (
    <Stack direction="horizontal" gap="tight" justify="end">
      <Button
        variant="ghost"
        size="xs"
        aria-label={`Edit ${marketplace.slug}`}
        onClick={() => onEdit(marketplace)}
      >
        Edit
      </Button>
      <Button
        variant="ghost"
        size="xs"
        aria-label={`Delete ${marketplace.slug}`}
        onClick={() => onDelete(marketplace)}
      >
        Delete
      </Button>
    </Stack>
  );
}

interface MarketplaceTableProps {
  marketplaces: Marketplace[];
  canManage: boolean;
  /** The Add marketplace button, shown in the empty state. */
  addAction?: React.ReactNode;
  /** A Marketplace was changed or deleted. */
  onChanged: (deleted?: string) => void;
}

export function MarketplaceTable({
  marketplaces,
  canManage,
  addAction,
  onChanged,
}: MarketplaceTableProps) {
  const wide = useFitsTable();
  const [editing, setEditing] = useState<Marketplace | null>(null);
  const [deleting, setDeleting] = useState<Marketplace | null>(null);

  if (!marketplaces.length) {
    return (
      <EmptyState
        icon="box"
        title="No Marketplaces available"
        description="No Marketplace sources are configured."
        action={addAction}
      />
    );
  }

  const actions = (m: Marketplace) =>
    canManage ? <RowActions marketplace={m} onEdit={setEditing} onDelete={setDeleting} /> : null;

  const columns: DataTableColumn<Marketplace>[] = [
    {
      id: 'repository',
      header: 'Repository',
      gridWidth: 'minmax(0, 1.4fr)',
      minWidth: '14rem',
      locked: true,
      sortable: true,
      sortAccessor: (m) => m.repository,
      cell: (m) => (
        <Stack gap="tight" minWidth="none">
          <Text as="span" size="supporting" weight="emphasis" truncate>
            {m.repository}
          </Text>
          <Text as="span" size="caption" color="muted" truncate>
            {m.slug} · {m.ref || 'default branch'}
          </Text>
        </Stack>
      ),
    },
    {
      id: 'source',
      header: 'Source',
      gridWidth: 'minmax(0, 1.6fr)',
      minWidth: '14rem',
      locked: true,
      cell: (m) => <SourceNote marketplace={m} />,
    },
    {
      id: 'origin',
      header: 'Origin',
      gridWidth: '6rem',
      cell: (m) => <Badge variant="outline">{m.origin}</Badge>,
    },
    {
      id: 'skills',
      header: 'Skills',
      gridWidth: '7rem',
      align: 'right',
      cell: (m) => (
        <Text as="span" size="caption" color="muted" tabular>
          {skillCount(m)}
        </Text>
      ),
    },
    { id: 'actions', header: '', pinEnd: true, locked: true, gridWidth: '8rem', cell: actions },
  ];

  return (
    <>
      {wide ? (
        <DataTable
          data={marketplaces}
          columns={columns}
          getRowKey={rowKey}
          searchFn={matches}
          searchPlaceholder="Search marketplaces"
          filteredEmptyMessage="No marketplaces match."
          noun="marketplaces"
          columnToggle={false}
          defaultSortId="repository"
        />
      ) : (
        <RecordList
          data={marketplaces}
          getRowKey={rowKey}
          sortBy={(m) => m.repository}
          noun="marketplaces"
          searchPlaceholder="Search marketplaces"
          searchFn={matches}
          filteredEmptyMessage="No marketplaces match."
          renderItem={(m) => (
            <RecordCard
              title={m.repository}
              subtitle={<SourceNote marketplace={m} />}
              trailing={actions(m)}
              fields={[
                { label: 'Slug', value: m.slug },
                { label: 'Ref', value: m.ref || 'default branch' },
                { label: 'Origin', value: m.origin },
                { label: 'Skills', value: skillCount(m) },
              ]}
            />
          )}
        />
      )}
      {editing && (
        <MarketplaceForm
          editing={editing}
          onClose={() => setEditing(null)}
          onSaved={() => {
            setEditing(null);
            onChanged();
          }}
        />
      )}
      {deleting && (
        <MarketplaceDeleteDialog
          marketplace={deleting}
          onClose={() => setDeleting(null)}
          onDeleted={() => {
            setDeleting(null);
            onChanged(deleting.slug);
          }}
        />
      )}
    </>
  );
}
