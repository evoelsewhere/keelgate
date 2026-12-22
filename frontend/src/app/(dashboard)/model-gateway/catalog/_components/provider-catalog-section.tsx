'use client';

import { useState, useCallback, useMemo } from 'react';
import { SegmentedControl, Stack, Text, Toggle } from '@keelgate/hades';
import { PermissionHint, RecordCard, SmartTable } from '@keelgate/components';
import type { DataTableColumn } from '@keelgate/components';
import { BadgeList } from '../../_components/badge-list';
import { NarrowRecordList } from '../../_components/narrow-record-list';
import {
  NonTokenPriceHint,
  PriceSummary,
  UnknownPrice,
  priceLine,
} from '../../_components/price-summary';
import type { ProviderModel, PricingEntry } from '../_types/catalog';
import { providerTitle } from '../_utils/catalog-constants';
import { useHasScope } from '../../../_components/permissions-provider';
import { ProviderBadge } from './provider-badge';
import { PricingOverlay, hasNonTokenPricing, hasTokenPricing } from './pricing-overlay';
import { useWideLayout } from '../../_components/use-wide-layout';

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

function EffectivePriceCell({ pricing }: { pricing?: PricingEntry }) {
  if (!pricing) return <UnknownPrice />;

  const tokenPricing = hasTokenPricing(pricing);
  const nonTokenPricing = hasNonTokenPricing(pricing);

  if (!tokenPricing && nonTokenPricing) {
    return <NonTokenPriceHint label="Non-token pricing — see model details" />;
  }

  return (
    <PriceSummary
      input={pricing.effective_input_cost_per_1m}
      output={pricing.effective_output_cost_per_1m}
      otherDims={nonTokenPricing}
      override={pricing.has_override}
    />
  );
}

function modelPriceLine(pricing?: PricingEntry): string {
  if (!pricing) return 'Unknown';
  const nonToken = !hasTokenPricing(pricing) && hasNonTokenPricing(pricing);
  return priceLine(
    {
      input: pricing.effective_input_cost_per_1m,
      output: pricing.effective_output_cost_per_1m,
    },
    nonToken,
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
  const wide = useWideLayout();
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
        header: 'Model ID',
        gridWidth: 'minmax(0, 2fr)',
        minWidth: '10rem',
        locked: true,
        // IDs share long prefixes and differ at the end, which truncation cuts
        // off, so they wrap (at the hyphens and colons) and are readable in full.
        wrap: true,
        sortable: true,
        sortAccessor: (m) => m.modelId,
        cell: (m) => (
          <Stack gap="none">
            <Text size="supporting" weight={m.enabled ? 'emphasis' : 'regular'} mono>
              {m.modelId}
            </Text>
            {m.displayName && (
              <Text size="caption" color="muted">
                {m.displayName}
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
        cell: (m) => <ProviderBadge provider={m.provider} />,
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
          <Text size="supporting" color="muted" mono>
            {m.family || '—'}
          </Text>
        ),
      },
      {
        id: 'effectivePrice',
        header: 'Effective Price',
        gridWidth: '9rem',
        minWidth: '7.5rem',
        headerTooltip:
          'The per-1M token price for a standard text request, after any platform overrides are applied.',
        sortable: true,
        sortAccessor: (m) =>
          m.pricing
            ? (m.pricing.effective_input_cost_per_1m ?? 0) +
              (m.pricing.effective_output_cost_per_1m ?? 0)
            : -1,
        cell: (m) => <EffectivePriceCell pricing={m.pricing} />,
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
        header: 'Dialects',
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
    <>
      {wide ? (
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
          emptyMessage="No provider models discovered yet."
          filteredEmptyMessage="No provider models match your filters."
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
                { label: 'Price', value: modelPriceLine(m.pricing) },
                { label: 'Family', value: m.family || '—' },
                { label: 'Provider', value: <ProviderBadge provider={m.provider} /> },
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
    </>
  );
}
