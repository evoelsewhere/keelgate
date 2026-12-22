'use client';

import { useState, useMemo } from 'react';
import { Button, Icon, SegmentedControl, Stack, Text } from '@keelgate/hades';
import { RecordCard, SmartTable } from '@keelgate/components';
import type { DataTableColumn } from '@keelgate/components';
import { BadgeList } from './badge-list';
import type { ModelObjectPricing, ModelRow } from '../_types';
import { useModelsContext } from '../_context/models-context';
import { AvailabilityDot } from './availability-dot';
import { GatewayPageHeader } from './gateway-page-header';
import { ModelDetailModal } from './model-detail-modal';
import { ModelCardGrid } from './model-card-grid';
import { NarrowRecordList } from './narrow-record-list';
import { NonTokenPriceHint, PriceSummary, UnknownPrice, priceLine } from './price-summary';
import { StatusLabel } from './status-label';
import { useWideLayout } from './use-wide-layout';

// ── Status filter options ─────────────────────────────────────────────────────

const STATUS_OPTIONS = [
  { value: 'available', label: 'Available', dot: 'bg-status-healthy' },
  { value: 'unavailable', label: 'Unavailable', dot: 'bg-status-error' },
];

// ── Search predicate ──────────────────────────────────────────────────────────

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

// The family is already printed above the id, so the id line shows only what
// tells models in the same family apart, which truncation (from the end) would
// otherwise cut off.
function withoutFamily(row: ModelRow): string {
  const prefix = `${row.family}/`;
  return row.id.startsWith(prefix) ? row.id.slice(prefix.length) : row.id;
}

// ── Non-token dimension rows ──────────────────────────────────────────────────

const NON_TOKEN_KEYS: (keyof ModelObjectPricing)[] = [
  'image_input_cost',
  'image_output_cost',
  'request_input_cost',
  'request_output_cost',
  'second_input_cost',
  'second_output_cost',
  'audio_input_cost_per_1m',
  'audio_output_cost_per_1m',
];

function hasAnyNonTokenPricing(pricing: ModelObjectPricing): boolean {
  return NON_TOKEN_KEYS.some((key) => ((pricing[key] as number | undefined) ?? 0) > 0);
}

// ── Effective price cell ──────────────────────────────────────────────────────

function EffectivePriceCell({ pricing }: { pricing?: ModelObjectPricing }) {
  if (!pricing) return <UnknownPrice />;
  if (pricing.non_token_only) {
    return <NonTokenPriceHint label="Non-token pricing — see model details" />;
  }
  return (
    <PriceSummary
      input={pricing.effective_input_cost_per_1m ?? 0}
      output={pricing.effective_output_cost_per_1m ?? 0}
      otherDims={hasAnyNonTokenPricing(pricing)}
    />
  );
}

// ── Load error ────────────────────────────────────────────────────────────────

function LoadError({ onRetry }: { onRetry: () => void }) {
  return (
    <Stack align="center" justify="center" paddingBlock="spacious" paddingInline="comfortable">
      <Stack gap="snug" align="center">
        <Icon name="alert-circle" color="muted" />
        <Text size="supporting" color="muted" align="center">
          Couldn&apos;t load models. The inference gateway may be unavailable.
        </Text>
        <Button variant="outline" size="sm" onClick={onRetry}>
          Try again
        </Button>
      </Stack>
    </Stack>
  );
}

// ── Narrow layout: one card per model ─────────────────────────────────────────

function ModelRecordCard({
  row,
  favourite,
  onToggleFavourite,
  onSelect,
}: {
  row: ModelRow;
  favourite: boolean;
  onToggleFavourite: () => void;
  onSelect: () => void;
}) {
  const pricing = row.pricing;
  const prices =
    pricing && !pricing.non_token_only
      ? {
          input: pricing.effective_input_cost_per_1m ?? 0,
          output: pricing.effective_output_cost_per_1m ?? 0,
        }
      : null;
  return (
    <RecordCard
      title={withoutFamily(row)}
      mono
      subtitle={row.family}
      label={`View details for ${row.name}`}
      onClick={onSelect}
      trailing={
        <StatusLabel status={row.status === 'available' ? 'healthy' : 'error'} size="caption">
          {row.status === 'available' ? 'Available' : 'Unavailable'}
        </StatusLabel>
      }
      fields={[
        { label: 'Price', value: priceLine(prices, Boolean(pricing?.non_token_only)) },
        ...(row.dialects.length > 0 ? [{ label: 'Dialects', value: row.dialects.join(', ') }] : []),
      ]}
      footer={
        <Stack direction="horizontal" align="center" justify="between" gap="snug">
          <Stack grow minWidth="none">
            <BadgeList values={row.capabilities} noun="capabilities" max={3} />
          </Stack>
          <Button
            variant="ghost"
            size="icon"
            aria-label={favourite ? 'Remove from favourites' : 'Add to favourites'}
            onClick={(e) => {
              e.stopPropagation();
              onToggleFavourite();
            }}
          >
            <Icon
              name="heart"
              size="2xs"
              color={favourite ? 'accent' : 'muted'}
              filled={favourite}
            />
          </Button>
        </Stack>
      }
    />
  );
}

// ── ModelsTab ─────────────────────────────────────────────────────────────────

export function ModelsTab() {
  const { models, status, favourites, toggleFavourite, refresh } = useModelsContext();
  const wide = useWideLayout();

  const [selectedModel, setSelectedModel] = useState<ModelRow | null>(null);
  const [availabilityFilter, setAvailabilityFilter] = useState<'all' | 'available' | 'unavailable'>(
    'all',
  );

  const availabilityCounts = useMemo(
    () => ({
      all: models.length,
      available: models.filter((m) => m.status === 'available').length,
      unavailable: models.filter((m) => m.status === 'unavailable').length,
    }),
    [models],
  );

  // Only capabilities present in the loaded models, so an option never yields an empty table.
  const capabilityOptions = useMemo(
    () =>
      [...new Set(models.flatMap((m) => m.capabilities))]
        .sort((a, b) => a.localeCompare(b))
        .map((c) => ({ value: c, label: c })),
    [models],
  );

  const filteredModels = useMemo(() => {
    if (availabilityFilter === 'all') return models;
    return models.filter((m) => m.status === availabilityFilter);
  }, [models, availabilityFilter]);

  const favouriteRows = useMemo(
    () => models.filter((m) => favourites.has(m.id)),
    [models, favourites],
  );

  const columns = useMemo<DataTableColumn<ModelRow>[]>(
    () => [
      {
        id: 'favourite',
        header: '',
        locked: true,
        gridWidth: '2.5rem',
        cell: (row) => {
          const isFav = favourites.has(row.id);
          return (
            <Button
              variant="ghost"
              size="icon-sm"
              dim={!isFav}
              aria-label={isFav ? 'Remove from favourites' : 'Add to favourites'}
              onClick={(e) => {
                e.stopPropagation();
                toggleFavourite(row.id);
              }}
            >
              <Icon name="heart" size="2xs" color={isFav ? 'accent' : 'muted'} filled={isFav} />
            </Button>
          );
        },
      },
      {
        id: 'name',
        header: 'Model',
        gridWidth: 'minmax(0, 2fr)',
        minWidth: '12rem',
        locked: true,
        sortable: true,
        sortAccessor: (row) => row.name,
        cell: (row) => (
          <Stack gap="none">
            <Text size="caption" color="subtle" transform="uppercase">
              {row.family}
            </Text>
            <Text size="supporting" weight="emphasis" mono>
              {withoutFamily(row)}
            </Text>
          </Stack>
        ),
      },
      {
        id: 'displayName',
        header: 'Name',
        gridWidth: 'minmax(0, 1.2fr)',
        minWidth: '8rem',
        defaultVisible: false,
        sortable: true,
        sortAccessor: (row) => row.name,
        cell: (row) => (
          <Text size="supporting" color="muted">
            {row.name}
          </Text>
        ),
      },
      {
        id: 'status',
        header: 'Availability',
        gridWidth: '8rem',
        minWidth: '6.5rem',
        filter: {
          mode: 'client',
          options: STATUS_OPTIONS,
          filterFn: (row, selected) => selected.has(row.status),
        },
        cell: (row) => (
          <Stack direction="horizontal" align="center" gap="snug">
            <AvailabilityDot status={row.status} />
            <Text size="supporting" color="muted">
              {row.status}
            </Text>
          </Stack>
        ),
      },
      {
        id: 'capabilities',
        header: 'Capabilities',
        gridWidth: 'minmax(0, 1.5fr)',
        minWidth: '8rem',
        filter: {
          mode: 'client',
          options: capabilityOptions,
          // Union: a model matches when it has any selected capability, as the gateway's ?capability= does.
          filterFn: (row, selected) => row.capabilities.some((c) => selected.has(c)),
        },
        cell: (row) => <BadgeList values={row.capabilities} maxRows={2} />,
      },
      {
        id: 'effectivePrice',
        header: 'Effective Price',
        gridWidth: '9rem',
        minWidth: '8rem',
        headerTooltip:
          'The per-1M token price for a standard text request, after any platform overrides are applied.',
        sortable: true,
        sortAccessor: (row) =>
          row.pricing
            ? (row.pricing.effective_input_cost_per_1m ?? 0) +
              (row.pricing.effective_output_cost_per_1m ?? 0)
            : -1,
        cell: (row) => <EffectivePriceCell pricing={row.pricing} />,
      },
      {
        id: 'dialects',
        header: 'Dialects',
        gridWidth: 'minmax(0, 1fr)',
        minWidth: '6rem',
        cell: (row) => <BadgeList values={row.dialects} maxRows={2} />,
      },
      {
        id: 'inputModalities',
        header: 'Input',
        gridWidth: 'minmax(0, 1fr)',
        minWidth: '6rem',
        defaultVisible: false,
        cell: (row) => <BadgeList values={row.input_modalities} maxRows={2} />,
      },
      {
        id: 'outputModalities',
        header: 'Output',
        gridWidth: 'minmax(0, 1fr)',
        minWidth: '6rem',
        defaultVisible: false,
        cell: (row) => <BadgeList values={row.output_modalities} maxRows={2} />,
      },
      {
        id: 'actions',
        header: '',
        pinEnd: true,
        locked: true,
        gridWidth: '2.5rem',
        cell: (row) => (
          <Button
            variant="ghost"
            size="icon-sm"
            aria-label="View model details"
            onClick={(e) => {
              e.stopPropagation();
              setSelectedModel(row);
            }}
          >
            <Icon name="more-vertical" size="2xs" />
          </Button>
        ),
      },
    ],
    [favourites, toggleFavourite, capabilityOptions],
  );

  const quickFilters = (
    <SegmentedControl
      aria-label="Filter models by availability"
      value={availabilityFilter}
      onChange={(v) => setAvailabilityFilter(v as typeof availabilityFilter)}
      options={[
        { value: 'all', label: 'All', count: availabilityCounts.all },
        { value: 'available', label: 'Available', count: availabilityCounts.available },
        { value: 'unavailable', label: 'Unavailable', count: availabilityCounts.unavailable },
      ]}
    />
  );
  const loadError = status === 'error' ? <LoadError onRetry={() => void refresh()} /> : undefined;

  return (
    <Stack gap="comfortable">
      <GatewayPageHeader
        title="Models"
        description="Every model your agents can call through the gateway. Pin the ones you use most."
      />

      <ModelCardGrid
        models={favouriteRows}
        onRemove={toggleFavourite}
        onSelect={setSelectedModel}
      />

      {wide ? (
        <SmartTable
          tableId="gatewayModels"
          data={filteredModels}
          columns={columns}
          getRowKey={(row) => row.id}
          noun="models"
          searchPlaceholder="Search models…"
          searchFn={modelMatchesSearch}
          defaultSortId="name"
          defaultSortDir="desc"
          error={loadError}
          emptyMessage="No models available."
          filteredEmptyMessage="No models match your filters."
          onRowClick={setSelectedModel}
          rowLabel={(row) => `View details for ${row.name}`}
          quickFilters={quickFilters}
        />
      ) : (
        <NarrowRecordList
          items={filteredModels}
          getKey={(row) => row.id}
          noun="models"
          searchPlaceholder="Search models…"
          searchFn={modelMatchesSearch}
          quickFilters={quickFilters}
          error={loadError}
          emptyMessage="No models available."
          filteredEmptyMessage="No models match your filters."
          renderCard={(row) => (
            <ModelRecordCard
              row={row}
              favourite={favourites.has(row.id)}
              onToggleFavourite={() => toggleFavourite(row.id)}
              onSelect={() => setSelectedModel(row)}
            />
          )}
        />
      )}

      <ModelDetailModal model={selectedModel} onClose={() => setSelectedModel(null)} />
    </Stack>
  );
}
