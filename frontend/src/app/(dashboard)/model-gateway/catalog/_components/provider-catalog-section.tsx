'use client';

import { useState, useCallback, useMemo } from 'react';
import { SegmentedControl, Stack, Text, Toggle } from '@keelgate/hades';
import {
  PermissionHint,
  RecordCard,
  SmartTable,
  useFitsTable,
  Branded,
} from '@keelgate/components';
import type { DataTableColumn } from '@keelgate/components';
import { BadgeList } from '../../_components/badge-list';
import { NarrowRecordList } from '../../_components/narrow-record-list';
import { priceLine } from '../../_components/price-format';
import { PriceCell } from '../../_components/price-summary';
import type { ProviderModel } from '../_types/catalog';
import { providerTitle } from '../_utils/catalog-constants';
import { DECISION_MODEL_SENTENCE } from '../_utils/providers';
import { useHasScope } from '../../../_components/permissions-provider';
import { PricingOverlay } from './pricing-overlay';
import { cellPricing } from '../_utils/entry-pricing';

// ── Types ─────────────────────────────────────────────────────────────────────

interface ProviderCatalogSectionProps {
  models: ProviderModel[];
}

// ── Helpers ───────────────────────────────────────────────────────────────────

function providerModelMatchesSearch(m: ProviderModel, q: string): boolean {
  return (
    m.modelId.toLowerCase().includes(q) ||
    m.displayName.toLowerCase().includes(q) ||
    m.family.toLowerCase().includes(q)
  );
}

type StatusFilter = 'all' | 'enabled' | 'disabled';

/** The distinct values of one field across the models, as filter options sorted by label. */
function distinctOptions(
  models: ProviderModel[],
  valuesOf: (m: ProviderModel) => string[],
  labelOf: (value: string) => string = (v) => v,
): { value: string; label: string }[] {
  const seen = new Set<string>();
  const opts: { value: string; label: string }[] = [];
  for (const m of models) {
    for (const value of valuesOf(m)) {
      if (value && !seen.has(value)) {
        seen.add(value);
        opts.push({ value, label: labelOf(value) });
      }
    }
  }
  return opts.sort((a, b) => a.label.localeCompare(b.label));
}

// ── Main component ────────────────────────────────────────────────────────────

export function ProviderCatalogSection({ models: initialModels }: ProviderCatalogSectionProps) {
  const canWrite = useHasScope('platform:catalog:write');
  const fitsTable = useFitsTable();
  const [localModels, setLocalModels] = useState(initialModels);
  const [detailModel, setDetailModel] = useState<ProviderModel | null>(null);
  const [statusFilter, setStatusFilter] = useState<StatusFilter>('all');

  const statusCounts = useMemo(
    () => ({
      all: localModels.length,
      enabled: localModels.filter((m) => m.enabled).length,
      disabled: localModels.filter((m) => !m.enabled).length,
    }),
    [localModels],
  );

  const filteredModels = useMemo(() => {
    if (statusFilter === 'all') return localModels;
    return localModels.filter((m) => (statusFilter === 'enabled') === m.enabled);
  }, [localModels, statusFilter]);

  const providerOptions = useMemo(
    () => distinctOptions(localModels, (m) => [m.provider], providerTitle),
    [localModels],
  );
  const familyOptions = useMemo(
    () => distinctOptions(localModels, (m) => [m.family]),
    [localModels],
  );
  const capabilityOptions = useMemo(
    () => distinctOptions(localModels, (m) => m.capabilities),
    [localModels],
  );

  const toggle = useCallback(async (provider: string, modelId: string, enabled: boolean) => {
    const setEnabled = (value: boolean) =>
      setLocalModels((prev) =>
        prev.map((m) =>
          m.provider === provider && m.modelId === modelId ? { ...m, enabled: value } : m,
        ),
      );
    setEnabled(enabled);
    try {
      const res = await fetch(
        `/api/catalog/provider-models/${encodeURIComponent(provider)}/${encodeURIComponent(modelId)}`,
        {
          method: 'PUT',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ enabled }),
        },
      );
      if (!res.ok) setEnabled(!enabled);
    } catch {
      setEnabled(!enabled);
    }
  }, []);

  const handleModelChange = useCallback((updated: ProviderModel) => {
    setLocalModels((prev) =>
      prev.map((m) =>
        m.provider === updated.provider && m.modelId === updated.modelId ? updated : m,
      ),
    );
    setDetailModel(updated);
  }, []);

  /** The switch that enables a model. Clicking it must not also open the model's detail. */
  const enabledToggle = useCallback(
    (m: ProviderModel) => (
      <Stack onClick={(e: React.MouseEvent) => e.stopPropagation()}>
        <PermissionHint allowed={canWrite} action="change the model catalog">
          <Toggle
            checked={m.enabled}
            onChange={(v) => void toggle(m.provider, m.modelId, v)}
            disabled={!canWrite}
            aria-label={`Enable ${m.modelId}`}
          />
        </PermissionHint>
      </Stack>
    ),
    [toggle, canWrite],
  );

  const columns = useMemo<DataTableColumn<ProviderModel>[]>(
    () => [
      {
        id: 'modelId',
        header: 'Model',
        gridWidth: 'minmax(0, 2fr)',
        minWidth: '10rem',
        locked: true,
        // IDs share long prefixes and differ at the end, which truncation cuts
        // off, so they wrap (at the hyphens and colons) and are readable in full.
        wrap: true,
        sortable: true,
        sortAccessor: (m) => m.displayName || m.modelId,
        cell: (m) => (
          <Stack gap="none">
            <Text size="supporting" weight={m.enabled ? 'emphasis' : 'regular'}>
              {m.displayName || m.modelId}
            </Text>
            {m.displayName && (
              <Text size="caption" color="subtle" mono>
                {m.modelId}
              </Text>
            )}
          </Stack>
        ),
      },
      {
        id: 'provider',
        header: 'Provider',
        gridWidth: '13rem',
        // The widest label, "AWS Bedrock: aus": truncating it drops the account alias.
        minWidth: '11rem',
        sortable: true,
        sortAccessor: (m) => m.provider,
        filter: {
          mode: 'client',
          options: providerOptions,
          filterFn: (m, selected) => selected.has(m.provider),
        },
        cell: (m) => (
          <Branded name={m.provider}>
            <Text size="supporting" color="muted">
              {providerTitle(m.provider)}
            </Text>
          </Branded>
        ),
      },
      {
        id: 'family',
        header: 'Family',
        gridWidth: '8rem',
        minWidth: '5rem',
        sortable: true,
        sortAccessor: (m) => m.family,
        filter: {
          mode: 'client',
          options: familyOptions,
          filterFn: (m, selected) => selected.has(m.family),
        },
        cell: (m) => (
          <Text size="supporting" color="muted">
            {m.family || 'None'}
          </Text>
        ),
      },
      {
        id: 'price',
        header: 'Price per 1M tokens',
        gridWidth: '13rem',
        minWidth: '12rem',
        align: 'right',
        headerTooltip: 'The price of a standard text request, after any price set here.',
        sortable: true,
        sortAccessor: (m) =>
          m.pricing
            ? (m.pricing.effective_input_cost_per_1m ?? 0) +
              (m.pricing.effective_output_cost_per_1m ?? 0)
            : -1,
        cell: (m) => (
          <PriceCell pricing={cellPricing(m.pricing)} override={m.pricing?.has_override ?? false} />
        ),
      },
      {
        id: 'capabilities',
        header: 'Capabilities',
        gridWidth: 'minmax(0, 1.5fr)',
        minWidth: '6rem',
        filter: {
          mode: 'client',
          options: capabilityOptions,
          filterFn: (m, selected) => [...selected].some((c) => m.capabilities.includes(c)),
        },
        cell: (m) => <BadgeList values={m.capabilities} maxRows={2} />,
      },
      {
        id: 'input',
        header: 'Input',
        gridWidth: 'minmax(0, 1fr)',
        minWidth: '4.5rem',
        defaultVisible: false,
        cell: (m) => <BadgeList values={m.inputModalities} maxRows={2} />,
      },
      {
        id: 'output',
        header: 'Output',
        gridWidth: 'minmax(0, 1fr)',
        minWidth: '4.5rem',
        defaultVisible: false,
        cell: (m) => <BadgeList values={m.outputModalities} maxRows={2} />,
      },
      {
        id: 'dialects',
        header: 'API',
        gridWidth: 'minmax(0, 1fr)',
        minWidth: '4.5rem',
        defaultVisible: false,
        cell: (m) => <BadgeList values={m.dialects} maxRows={2} />,
      },
      {
        id: 'enabled',
        header: 'Enabled',
        gridWidth: '5.5rem',
        minWidth: '4.5rem',
        locked: true,
        cell: enabledToggle,
      },
    ],
    [enabledToggle, providerOptions, familyOptions, capabilityOptions],
  );

  const quickFilters = (
    <SegmentedControl
      aria-label="Filter provider models by status"
      value={statusFilter}
      onChange={(v) => setStatusFilter(v as StatusFilter)}
      options={[
        { value: 'all', label: 'All', count: statusCounts.all },
        { value: 'enabled', label: 'Enabled', count: statusCounts.enabled },
        { value: 'disabled', label: 'Disabled', count: statusCounts.disabled },
      ]}
    />
  );

  return (
    <Stack gap="snug">
      {localModels.some((m) => m.capabilities.includes('decision')) && (
        <Text size="supporting" color="muted">
          {DECISION_MODEL_SENTENCE}
        </Text>
      )}
      {fitsTable ? (
        <SmartTable
          tableId="catalogProviders"
          data={filteredModels}
          columns={columns}
          getRowKey={(m) => `${m.provider}/${m.modelId}`}
          noun="provider models"
          searchPlaceholder="Search models…"
          searchFn={providerModelMatchesSearch}
          defaultSortId="modelId"
          defaultSortDir="asc"
          emptyMessage="No provider models yet"
          filteredEmptyMessage="No provider models match"
          onRowClick={setDetailModel}
          rowLabel={(m) => `View pricing for ${m.modelId}`}
          quickFilters={quickFilters}
        />
      ) : (
        <NarrowRecordList
          items={filteredModels}
          getKey={(m) => `${m.provider}/${m.modelId}`}
          noun="provider models"
          searchPlaceholder="Search models…"
          searchFn={providerModelMatchesSearch}
          quickFilters={quickFilters}
          emptyMessage="No provider models discovered yet."
          filteredEmptyMessage="No provider models match your filters."
          renderCard={(m) => (
            <RecordCard
              title={m.displayName || m.modelId}
              subtitle={
                m.displayName ? (
                  <Text size="caption" color="muted" mono truncate title={m.modelId}>
                    {m.modelId}
                  </Text>
                ) : undefined
              }
              label={`View pricing for ${m.modelId}`}
              onClick={() => setDetailModel(m)}
              fields={[
                { label: 'Price', value: priceLine(cellPricing(m.pricing)) },
                { label: 'Family', value: m.family || 'None' },
                { label: 'Provider', value: providerTitle(m.provider) },
                ...(m.capabilities.includes('decision')
                  ? [{ label: 'Capability', value: 'decision' }]
                  : []),
              ]}
              footer={
                <Stack direction="horizontal" align="center" justify="between" gap="snug">
                  <Text size="caption" color="muted">
                    {m.enabled ? 'Enabled' : 'Disabled'}
                  </Text>
                  {enabledToggle(m)}
                </Stack>
              }
            />
          )}
        />
      )}

      {detailModel && (
        <PricingOverlay
          model={detailModel}
          open
          onClose={() => setDetailModel(null)}
          onModelChange={handleModelChange}
          onToggleEnabled={toggle}
        />
      )}
    </Stack>
  );
}
