'use client';

import { useState, useMemo } from 'react';
import { Button, Icon, SegmentedControl, Stack, StatusDot, Text } from '@keelgate/hades';
import {
  ManagedInGitBadge,
  PermissionHint,
  RecordCard,
  SmartTable,
  useIsDesktop,
} from '@keelgate/components';
import type { DataTableColumn } from '@keelgate/components';
import { NarrowRecordList } from '../../_components/narrow-record-list';
import {
  NonTokenPriceHint,
  PriceSummary,
  UnknownPrice,
  priceLine,
} from '../../_components/price-summary';
import { StatusLabel } from '../../_components/status-label';
import type { VirtualModel } from '../_types/catalog';
import { providerTitle, STRATEGY_LABELS } from '../_utils/catalog-constants';
import { vmFullId } from '../_utils/catalog-api';
import { StrategyBadge } from './strategy-badge';
import { useHasScope } from '../../../_components/permissions-provider';
import { useWideLayout } from '../../_components/use-wide-layout';

interface VirtualModelsSectionProps {
  models: VirtualModel[];
  onSelect: (m: VirtualModel) => void;
  /** False when the platform takes virtual models from the configuration repository only. */
  apiAuthoring?: boolean;
}

function virtualModelMatchesSearch(m: VirtualModel, q: string): boolean {
  return (
    m.family.toLowerCase().includes(q) ||
    m.name.toLowerCase().includes(q) ||
    m.displayName.toLowerCase().includes(q)
  );
}

function VmEffectivePriceCell({ model }: { model: VirtualModel }) {
  if (!model.pricing) return <UnknownPrice />;
  if (model.pricing.non_token_only) {
    return (
      <NonTokenPriceHint label="Non-token pricing — priced by image, request, second, or audio dimensions, not tokens" />
    );
  }
  return (
    <PriceSummary
      input={model.pricing.effective_input_cost_per_1m ?? 0}
      output={model.pricing.effective_output_cost_per_1m ?? 0}
    />
  );
}

function vmPriceLine(model: VirtualModel): string {
  const p = model.pricing;
  if (!p) return 'Unknown';
  return priceLine(
    {
      input: p.effective_input_cost_per_1m ?? 0,
      output: p.effective_output_cost_per_1m ?? 0,
    },
    Boolean(p.non_token_only),
  );
}

/** One dot per route, filled when the route takes traffic. The title names provider and state. */
function RouteDots({ model }: { model: VirtualModel }) {
  return (
    <Stack direction="horizontal" align="center" gap="tight">
      {model.routes.map((r, ri) => (
        <StatusDot
          key={r.id || ri}
          status={r.enabled ? 'healthy' : 'muted'}
          size="sm"
          title={`${providerTitle(r.provider)} (${r.enabled ? 'active' : 'disabled'})`}
        />
      ))}
    </Stack>
  );
}

const NEW_VIRTUAL_MODEL: VirtualModel = {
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

export function VirtualModelsSection({
  models,
  onSelect,
  apiAuthoring = true,
}: VirtualModelsSectionProps) {
  const canWrite = useHasScope('platform:catalog:write');
  const isDesktop = useIsDesktop();
  const wide = useWideLayout();
  const [statusFilter, setStatusFilter] = useState<'all' | 'enabled' | 'disabled'>('all');

  const statusCounts = useMemo(
    () => ({
      all: models.length,
      enabled: models.filter((m) => m.enabled).length,
      disabled: models.filter((m) => !m.enabled).length,
    }),
    [models],
  );

  const filteredModels = useMemo(() => {
    if (statusFilter === 'all') return models;
    return models.filter((m) => (statusFilter === 'enabled') === m.enabled);
  }, [models, statusFilter]);

  const columns = useMemo<DataTableColumn<VirtualModel>[]>(
    () => [
      {
        id: 'name',
        header: 'Virtual Model',
        gridWidth: 'minmax(0, 2fr)',
        minWidth: '11rem',
        locked: true,
        sortable: true,
        sortAccessor: (m) => m.name,
        cell: (m) => (
          <Stack gap="tight">
            <Text size="caption" color="subtle">
              {m.family}
            </Text>
            <Stack direction="horizontal" align="center" gap="snug" wrap>
              <Text size="supporting" weight="emphasis" mono>
                {m.name}
              </Text>
              {m.declared && <ManagedInGitBadge repository={m.repository} />}
            </Stack>
            <Text size="caption" color="muted">
              {m.displayName}
            </Text>
          </Stack>
        ),
      },
      {
        id: 'strategy',
        header: 'Strategy',
        gridWidth: '10rem',
        minWidth: '9rem',
        cell: (m) => <StrategyBadge strategy={m.strategy} />,
      },
      {
        id: 'effectivePrice',
        header: 'Effective Price',
        gridWidth: '9rem',
        minWidth: '8rem',
        headerTooltip:
          'The lowest per-1M token price across all token-priced enabled routes, after overrides. Routes without token pricing are excluded.',
        sortable: true,
        sortAccessor: (m) =>
          m.pricing
            ? (m.pricing.effective_input_cost_per_1m ?? 0) +
              (m.pricing.effective_output_cost_per_1m ?? 0)
            : -1,
        cell: (m) => <VmEffectivePriceCell model={m} />,
      },
      {
        id: 'routes',
        header: 'Routes',
        gridWidth: '6rem',
        minWidth: '5rem',
        sortable: true,
        sortAccessor: (m) => m.routes.length,
        cell: (m) => (
          <Stack direction="horizontal" align="center" gap="tight">
            <Text size="supporting">{m.routes.length}</Text>
            <RouteDots model={m} />
          </Stack>
        ),
      },
      {
        id: 'status',
        header: 'Status',
        gridWidth: '7rem',
        minWidth: '6rem',
        cell: (m) => (
          <StatusLabel status={m.enabled ? 'healthy' : 'muted'} muted={!m.enabled}>
            {m.enabled ? 'Enabled' : 'Disabled'}
          </StatusLabel>
        ),
      },
      {
        id: 'chevron',
        header: '',
        pinEnd: true,
        locked: true,
        gridWidth: '2.5rem',
        cell: () => <Icon name="chevron-right" color="muted" />,
      },
    ],
    [],
  );

  const quickFilters = (
    <SegmentedControl
      aria-label="Filter virtual models by status"
      value={statusFilter}
      onChange={(v) => setStatusFilter(v as typeof statusFilter)}
      options={[
        { value: 'all', label: 'All', count: statusCounts.all },
        { value: 'enabled', label: 'Enabled', count: statusCounts.enabled },
        { value: 'disabled', label: 'Disabled', count: statusCounts.disabled },
      ]}
    />
  );

  const newModelAction = apiAuthoring ? (
    <PermissionHint allowed={canWrite} action="change the model catalog">
      <Button
        size={isDesktop ? 'sm' : 'lg'}
        disabled={!canWrite}
        onClick={() => onSelect(NEW_VIRTUAL_MODEL)}
      >
        <Icon name="plus" size="2xs" />
        New Virtual Model
      </Button>
    </PermissionHint>
  ) : undefined;

  if (!wide) {
    return (
      <NarrowRecordList
        items={filteredModels}
        getKey={(m) => m.id}
        noun="virtual models"
        searchPlaceholder="Search virtual models…"
        searchFn={virtualModelMatchesSearch}
        quickFilters={quickFilters}
        toolbarActions={newModelAction}
        emptyMessage="No virtual models configured."
        filteredEmptyMessage="No virtual models match your filters."
        renderCard={(m) => (
          <RecordCard
            title={vmFullId(m)}
            mono
            subtitle={m.displayName || undefined}
            label={`Open virtual model ${vmFullId(m)}`}
            onClick={() => onSelect(m)}
            trailing={
              <StatusLabel
                status={m.enabled ? 'healthy' : 'muted'}
                size="caption"
                muted={!m.enabled}
              >
                {m.enabled ? 'Enabled' : 'Disabled'}
              </StatusLabel>
            }
            fields={[
              { label: 'Strategy', value: STRATEGY_LABELS[m.strategy] },
              { label: 'Price', value: vmPriceLine(m) },
              {
                label: 'Routes',
                value: (
                  <Stack direction="horizontal" align="center" gap="snug">
                    <Text size="caption">{m.routes.length}</Text>
                    <RouteDots model={m} />
                  </Stack>
                ),
              },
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
      tableId="catalogVirtualModels"
      data={filteredModels}
      columns={columns}
      getRowKey={(m) => m.id}
      noun="virtual models"
      searchPlaceholder="Search virtual models…"
      searchFn={virtualModelMatchesSearch}
      defaultSortId="name"
      defaultSortDir="asc"
      emptyMessage="No virtual models configured."
      filteredEmptyMessage="No virtual models match your filters."
      onRowClick={onSelect}
      rowLabel={(m) => `Open virtual model ${vmFullId(m)}`}
      quickFilters={quickFilters}
      toolbarActions={newModelAction}
    />
  );
}
