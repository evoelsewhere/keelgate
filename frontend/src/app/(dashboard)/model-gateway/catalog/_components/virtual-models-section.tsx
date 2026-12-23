'use client';

import { useState, useMemo } from 'react';
import { SegmentedControl, Stack, Text } from '@keelgate/hades';
import {
  ManagedInGitBadge,
  RecordCard,
  RecordList,
  SmartTable,
  useFitsTable,
} from '@keelgate/components';
import type { DataTableColumn } from '@keelgate/components';
import { priceLine } from '../../_components/price-format';
import { PriceCell } from '../../_components/price-summary';
import { StatusLabel } from '../../_components/status-label';
import type { RouteTarget, VirtualModel } from '../_types/catalog';
import { providerTitle, STRATEGY_LABELS } from '../_utils/catalog-constants';
import { vmFullId } from '../_utils/catalog-api';

interface VirtualModelsSectionProps {
  models: VirtualModel[];
  onSelect: (m: VirtualModel) => void;
}

function virtualModelMatchesSearch(m: VirtualModel, q: string): boolean {
  return (
    m.family.toLowerCase().includes(q) ||
    m.name.toLowerCase().includes(q) ||
    m.displayName.toLowerCase().includes(q)
  );
}

/** How many of a model's routes are named before the rest are counted. */
const NAMED_ROUTES = 2;

/** The provider models a virtual model routes to, in the order they are tried. */
function RoutesTo({ routes }: { routes: RouteTarget[] }) {
  if (routes.length === 0) {
    return (
      <Text size="supporting" color="subtle">
        No route
      </Text>
    );
  }
  const ordered = [...routes].sort((a, b) => a.priority - b.priority);
  const more = ordered.length - NAMED_ROUTES;
  return (
    <Stack gap="tight" minWidth="none">
      {ordered.slice(0, NAMED_ROUTES).map((r, i) => {
        const text = `${providerTitle(r.provider)}, ${r.modelId}${r.enabled ? '' : ' (off)'}`;
        return (
          <Text
            key={r.id || i}
            size="caption"
            color={r.enabled ? 'muted' : 'subtle'}
            truncate
            title={text}
          >
            {text}
          </Text>
        );
      })}
      {more > 0 && (
        <Text size="caption" color="subtle">
          +{more} more
        </Text>
      )}
    </Stack>
  );
}

const Disabled = () => (
  <StatusLabel status="muted" size="caption" muted>
    Disabled
  </StatusLabel>
);

/** What the editor opens with for a model that does not exist yet. */
export const NEW_VIRTUAL_MODEL: VirtualModel = {
  id: '__new__',
  family: '',
  name: '',
  displayName: '',
  description: '',
  strategy: 'priority',
  routes: [],
  enabled: true,
  declared: false,
};

export function VirtualModelsSection({ models, onSelect }: VirtualModelsSectionProps) {
  const fitsTable = useFitsTable();
  const [statusFilter, setStatusFilter] = useState<'all' | 'enabled' | 'disabled'>('all');
  const disabled = models.filter((m) => !m.enabled).length;

  const filteredModels = useMemo(() => {
    if (statusFilter === 'all') return models;
    return models.filter((m) => (statusFilter === 'enabled') === m.enabled);
  }, [models, statusFilter]);

  const columns = useMemo<DataTableColumn<VirtualModel>[]>(
    () => [
      {
        id: 'name',
        header: 'Model',
        gridWidth: 'minmax(0, 2fr)',
        minWidth: '12rem',
        locked: true,
        sortable: true,
        sortAccessor: (m) => m.displayName || m.name,
        cell: (m) => (
          <Stack gap="none" minWidth="none">
            <Stack direction="horizontal" align="center" gap="snug" wrap>
              <Text size="supporting" weight="emphasis">
                {m.displayName || vmFullId(m)}
              </Text>
              {m.declared && <ManagedInGitBadge repository={m.repository} />}
            </Stack>
            <Text size="caption" color="subtle" mono truncate title={vmFullId(m)}>
              {vmFullId(m)}
            </Text>
          </Stack>
        ),
      },
      {
        id: 'routes',
        header: 'Routes to',
        gridWidth: 'minmax(0, 2fr)',
        minWidth: '12rem',
        cell: (m) => <RoutesTo routes={m.routes} />,
      },
      {
        id: 'strategy',
        header: 'Strategy',
        gridWidth: '9rem',
        minWidth: '8rem',
        cell: (m) => (
          <Text size="supporting" color="muted">
            {STRATEGY_LABELS[m.strategy]}
          </Text>
        ),
      },
      {
        id: 'price',
        header: 'Price per 1M tokens',
        gridWidth: '13rem',
        minWidth: '12rem',
        align: 'right',
        headerTooltip:
          'The lowest price across the enabled routes billed by tokens, after prices set here.',
        sortable: true,
        sortAccessor: (m) =>
          m.pricing && !m.pricing.non_token_only
            ? (m.pricing.effective_input_cost_per_1m ?? 0) +
              (m.pricing.effective_output_cost_per_1m ?? 0)
            : -1,
        cell: (m) => <PriceCell pricing={m.pricing} />,
      },
      {
        id: 'status',
        header: 'Status',
        gridWidth: '6rem',
        minWidth: '6rem',
        // Words only where it is not the usual.
        cell: (m) => (m.enabled ? null : <Disabled />),
      },
    ],
    [],
  );

  const shared = {
    noun: 'virtual models',
    searchPlaceholder: 'Search virtual models…',
    searchFn: virtualModelMatchesSearch,
    filtered: statusFilter !== 'all',
    onClearFilters: () => setStatusFilter('all'),
    filteredEmptyMessage: 'No virtual models match',
    emptyMessage: 'No virtual models yet',
  };
  const quickFilters =
    disabled > 0 ? (
      <SegmentedControl
        aria-label="Filter virtual models by status"
        value={statusFilter}
        onChange={(v) => setStatusFilter(v as typeof statusFilter)}
        options={[
          { value: 'all', label: 'All', count: models.length },
          { value: 'enabled', label: 'Enabled', count: models.length - disabled },
          { value: 'disabled', label: 'Disabled', count: disabled },
        ]}
      />
    ) : undefined;

  if (!fitsTable) {
    return (
      <RecordList
        {...shared}
        data={filteredModels}
        getRowKey={(m) => m.id}
        sortBy={(m) => m.displayName || m.name}
        toolbar={quickFilters}
        renderItem={(m) => (
          <RecordCard
            title={m.displayName || vmFullId(m)}
            mono={!m.displayName}
            subtitle={m.displayName ? vmFullId(m) : undefined}
            label={`Open virtual model ${vmFullId(m)}`}
            onClick={() => onSelect(m)}
            trailing={m.enabled ? undefined : <Disabled />}
            fields={[
              { label: 'Price', value: priceLine(m.pricing) },
              { label: 'Strategy', value: STRATEGY_LABELS[m.strategy] },
              { label: 'Routes', value: String(m.routes.length) },
            ]}
            footer={
              m.declared ? (
                <Stack direction="horizontal">
                  <ManagedInGitBadge repository={m.repository} />
                </Stack>
              ) : undefined
            }
          />
        )}
      />
    );
  }

  return (
    <SmartTable
      {...shared}
      tableId="catalogVirtualModels"
      data={filteredModels}
      columns={columns}
      getRowKey={(m) => m.id}
      defaultSortId="name"
      defaultSortDir="asc"
      onRowClick={onSelect}
      rowLabel={(m) => `Open virtual model ${vmFullId(m)}`}
      quickFilters={quickFilters}
    />
  );
}
