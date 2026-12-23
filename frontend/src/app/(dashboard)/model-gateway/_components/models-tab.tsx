'use client';

import { useMemo, useState } from 'react';
import Link from 'next/link';
import { Button, EmptyState, Icon, SegmentedControl, Stack, Text } from '@keelgate/hades';
import {
  PageHeader,
  RecordCard,
  RecordList,
  ScrollRow,
  SmartTable,
  useFitsTable,
  ModelMark,
} from '@keelgate/components';
import type { DataTableColumn } from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { useHasScope } from '../../_components/permissions-provider';
import type { ModelRow } from '../_types';
import { useModelsContext } from '../_context/models-context';
import { CopyId } from './copy-id';
import { ModelDetailModal } from './model-detail-modal';
import { priceLine } from './price-format';
import { PriceCell } from './price-summary';
import { StatusLabel } from './status-label';

function modelMatchesSearch(row: ModelRow, q: string): boolean {
  return (
    row.owned_by.toLowerCase().includes(q) ||
    row.family.toLowerCase().includes(q) ||
    row.name.toLowerCase().includes(q) ||
    row.id.toLowerCase().includes(q) ||
    row.capabilities.some((c) => c.toLowerCase().includes(q)) ||
    row.dialects.some((d) => d.toLowerCase().includes(q))
  );
}

/** The order the price column sorts by; models without a token price stand together. */
function priceOrder({ pricing }: ModelRow): number {
  if (!pricing || pricing.non_token_only) return -1;
  return (pricing.effective_input_cost_per_1m ?? 0) + (pricing.effective_output_cost_per_1m ?? 0);
}

const optionsOf = (values: string[]) =>
  [...new Set(values)].sort((a, b) => a.localeCompare(b)).map((v) => ({ value: v, label: v }));

const listed = (values: string[]) => (
  <Text size="supporting" color="muted">
    {values.join(', ')}
  </Text>
);

// ── Cells ─────────────────────────────────────────────────────────────────────

/** The display name where it says more than the id, then the id; a status only when it matters. */
function ModelName({ row }: { row: ModelRow }) {
  const named = row.name !== row.id;
  const down = row.status !== 'available';
  return (
    <Stack direction="horizontal" align="center" gap="snug" minWidth="none">
      <ModelMark family={row.family || row.owned_by} />
      <Stack gap="none" minWidth="none">
        <Stack direction="horizontal" align="center" gap="snug" minWidth="none">
          <Text
            size="supporting"
            weight="emphasis"
            mono={!named}
            truncate
            title={row.name}
            {...(down && { color: 'subtle' as const })}
          >
            {row.name}
          </Text>
          {down && (
            <StatusLabel status="error" size="caption">
              Unavailable
            </StatusLabel>
          )}
        </Stack>
        {named && (
          <Text size="caption" color="subtle" mono truncate title={row.id}>
            {row.id}
          </Text>
        )}
      </Stack>
      <CopyId id={row.id} />
    </Stack>
  );
}

function FavouriteButton({
  favourite,
  onToggle,
  size,
}: {
  favourite: boolean;
  onToggle: () => void;
  size: 'icon' | 'icon-sm';
}) {
  return (
    <Button
      variant="ghost"
      size={size}
      dim={!favourite}
      aria-label={favourite ? 'Remove from favourites' : 'Add to favourites'}
      aria-pressed={favourite}
      onClick={(e) => {
        e.stopPropagation();
        onToggle();
      }}
    >
      <Icon name="heart" size="2xs" color={favourite ? 'accent' : 'muted'} filled={favourite} />
    </Button>
  );
}

// ── ModelsTab ─────────────────────────────────────────────────────────────────

type Quick = 'all' | 'favourites' | 'unavailable';

export function ModelsTab() {
  const { models, status, favourites, toggleFavourite, refresh } = useModelsContext();
  const fitsTable = useFitsTable();
  const mayOpenCatalog = useHasScope('platform:catalog:read');
  const [selectedModel, setSelectedModel] = useState<ModelRow | null>(null);
  const [quick, setQuick] = useState<Quick>('all');

  const unavailable = models.filter((m) => m.status !== 'available').length;
  const rows = useMemo(() => {
    if (quick === 'favourites') return models.filter((m) => favourites.has(m.id));
    if (quick === 'unavailable') return models.filter((m) => m.status !== 'available');
    return models;
  }, [models, favourites, quick]);

  const columns = useMemo<DataTableColumn<ModelRow>[]>(
    () => [
      {
        id: 'favourite',
        header: '',
        locked: true,
        gridWidth: '2.5rem',
        cell: (row) => (
          <FavouriteButton
            size="icon-sm"
            favourite={favourites.has(row.id)}
            onToggle={() => toggleFavourite(row.id)}
          />
        ),
      },
      {
        id: 'name',
        header: 'Model',
        gridWidth: 'minmax(0, 2fr)',
        minWidth: '16rem',
        locked: true,
        sortable: true,
        sortAccessor: (row) => row.name,
        cell: (row) => <ModelName row={row} />,
      },
      {
        id: 'capabilities',
        header: 'Can do',
        gridWidth: 'minmax(0, 1fr)',
        minWidth: '7rem',
        wrap: true,
        filter: {
          mode: 'client',
          options: optionsOf(models.flatMap((m) => m.capabilities)),
          // Union: a model matches when it has any selected capability, as the gateway's ?capability= does.
          filterFn: (row, selected) => row.capabilities.some((c) => selected.has(c)),
        },
        cell: (row) => listed(row.capabilities),
      },
      {
        id: 'price',
        header: 'Price per 1M tokens',
        gridWidth: '13rem',
        minWidth: '12rem',
        align: 'right',
        sortable: true,
        sortAccessor: priceOrder,
        cell: (row) => <PriceCell pricing={row.pricing} />,
      },
      {
        id: 'dialects',
        header: 'API',
        gridWidth: 'minmax(0, 1fr)',
        minWidth: '7rem',
        wrap: true,
        cell: (row) => listed(row.dialects),
      },
      {
        id: 'vendor',
        header: 'Vendor',
        gridWidth: '8rem',
        minWidth: '6rem',
        defaultVisible: false,
        filter: {
          mode: 'client',
          options: optionsOf(models.map((m) => m.family).filter((f) => f !== '')),
          filterFn: (row, selected) => selected.has(row.family),
        },
        cell: (row) => (
          <Text size="supporting" color="muted">
            {row.family}
          </Text>
        ),
      },
      {
        id: 'inputModalities',
        header: 'Input',
        gridWidth: 'minmax(0, 1fr)',
        minWidth: '6rem',
        defaultVisible: false,
        cell: (row) => listed(row.input_modalities),
      },
      {
        id: 'outputModalities',
        header: 'Output',
        gridWidth: 'minmax(0, 1fr)',
        minWidth: '6rem',
        defaultVisible: false,
        cell: (row) => listed(row.output_modalities),
      },
    ],
    [models, favourites, toggleFavourite],
  );

  const quickFilters = (
    <SegmentedControl
      aria-label="Show models"
      value={quick}
      onChange={(v) => setQuick(v as Quick)}
      options={[
        { value: 'all', label: 'All', count: models.length },
        { value: 'favourites', label: 'Favourites', count: favourites.size },
        ...(unavailable > 0
          ? [{ value: 'unavailable', label: 'Unavailable', count: unavailable }]
          : []),
      ]}
    />
  );

  const nothing =
    status === 'error' ? (
      <Stack role="alert">
        <EmptyState
          bare
          icon="triangle-alert"
          title="Models did not load"
          description="The model gateway did not answer."
          action={
            <Button variant="outline" onClick={() => void refresh()}>
              Try again
            </Button>
          }
        />
      </Stack>
    ) : models.length === 0 ? (
      <EmptyState
        bare
        icon="layers"
        title="No models yet"
        description="An admin adds providers and models in the catalog."
        action={
          mayOpenCatalog ? (
            <Button asChild variant="outline">
              <Link href={APP_ROUTES.modelGateway.catalog}>Open catalog</Link>
            </Button>
          ) : undefined
        }
      />
    ) : undefined;

  const shared = {
    noun: 'models',
    searchPlaceholder: 'Search models…',
    searchFn: modelMatchesSearch,
    filtered: quick !== 'all',
    onClearFilters: () => setQuick('all'),
    filteredEmptyMessage: 'No models match',
    bodyState: nothing,
  };

  return (
    <Stack gap="comfortable">
      <PageHeader
        title="Models"
        description="Models you can call through the gateway, and what they cost."
      />

      {fitsTable ? (
        <SmartTable
          {...shared}
          tableId="gatewayModels"
          data={rows}
          columns={columns}
          getRowKey={(row) => row.id}
          defaultSortId="name"
          defaultSortDir="asc"
          onRowClick={setSelectedModel}
          rowLabel={(row) => `View details for ${row.name}`}
          quickFilters={quickFilters}
        />
      ) : (
        <RecordList
          {...shared}
          data={rows}
          getRowKey={(row) => row.id}
          sortBy={(row) => row.name}
          toolbar={<ScrollRow>{quickFilters}</ScrollRow>}
          renderItem={(row) => (
            <RecordCard
              leading={<ModelMark family={row.family || row.owned_by} />}
              title={row.name}
              mono={row.name === row.id}
              subtitle={row.name === row.id ? undefined : row.id}
              label={`View details for ${row.name}`}
              onClick={() => setSelectedModel(row)}
              trailing={
                <>
                  {row.status !== 'available' && (
                    <StatusLabel status="error" size="caption">
                      Unavailable
                    </StatusLabel>
                  )}
                  <CopyId id={row.id} />
                  <FavouriteButton
                    size="icon"
                    favourite={favourites.has(row.id)}
                    onToggle={() => toggleFavourite(row.id)}
                  />
                </>
              }
              footer={
                <Stack direction="horizontal" gap="cozy" wrap>
                  <Text size="caption" tabular>
                    {priceLine(row.pricing)}
                  </Text>
                  <Text size="caption" color="muted">
                    {row.capabilities.join(', ')}
                  </Text>
                </Stack>
              }
            />
          )}
        />
      )}

      <ModelDetailModal model={selectedModel} onClose={() => setSelectedModel(null)} />
    </Stack>
  );
}
