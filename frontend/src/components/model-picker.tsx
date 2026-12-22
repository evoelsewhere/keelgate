'use client';

/** @tier 2 — keelgate-domain-aware: governed model selection (family groups, pricing, threshold search). Used by: agents builder, agents configuration, model-gateway routes (planned). */

import { useMemo, useState } from 'react';
import { Input, RadioGroup, RadioGroupItem, Stack, Text, SectionLabel } from '@keelgate/hades';
import type { ModelObject } from '@keelgate/shared/api';
import { OptionRow } from './option-row';

function formatPrice(pricing?: {
  effective_input_cost_per_1m?: number;
  effective_output_cost_per_1m?: number;
}) {
  if (!pricing) return null;
  const inp = pricing.effective_input_cost_per_1m;
  const out = pricing.effective_output_cost_per_1m;
  if (inp == null || out == null) return null;
  const f = (n: number) => (Number.isInteger(n) ? String(n) : n.toFixed(2).replace(/0$/, ''));
  return `$${f(inp)} / $${f(out)} · Mtok`;
}

// A list longer than this gets a filter box.
const MODEL_SEARCH_THRESHOLD = 8;

/** The vendors' own spelling; another family gets a capital letter. */
const VENDORS: Record<string, string> = { openai: 'OpenAI', deepseek: 'DeepSeek' };
const vendorName = (family: string) =>
  VENDORS[family] ?? `${family.charAt(0).toUpperCase()}${family.slice(1)}`;

export function ModelPicker({
  models,
  value,
  onChange,
  disabled = false,
}: {
  models: ModelObject[];
  value: string;
  onChange: (id: string) => void;
  /** Read-only, for callers who may not change the model. */
  disabled?: boolean;
}) {
  const [modelSearch, setModelSearch] = useState('');

  // Filtered and grouped by family, so 30+ models stay navigable.
  const modelFamilies = useMemo(() => {
    const q = modelSearch.trim().toLowerCase();
    const filtered = q
      ? models.filter((m) =>
          [m.display_name, m.id, m.owned_by, m.family].some((s) =>
            (s ?? '').toLowerCase().includes(q),
          ),
        )
      : models;
    const byFamily = new Map<string, typeof filtered>();
    for (const m of filtered) {
      const family = m.family || 'other';
      const list = byFamily.get(family);
      if (list) list.push(m);
      else byFamily.set(family, [m]);
    }
    return [...byFamily.entries()].sort(([a], [b]) => a.localeCompare(b));
  }, [models, modelSearch]);

  return (
    <Stack gap="cozy">
      {models.length > MODEL_SEARCH_THRESHOLD && (
        <Input
          value={modelSearch}
          onChange={(e) => setModelSearch(e.target.value)}
          placeholder="Filter models by name, id, or provider…"
          aria-label="Filter models"
          disabled={disabled}
        />
      )}

      <RadioGroup value={value} onValueChange={onChange} aria-label="Model" disabled={disabled}>
        <Stack gap="cozy">
          {modelFamilies.map(([family, familyModels]) => (
            <Stack key={family} gap="snug">
              <SectionLabel>{vendorName(family)}</SectionLabel>
              <ModelRows
                models={familyModels}
                selectedId={value}
                onSelect={onChange}
                disabled={disabled}
              />
            </Stack>
          ))}
          {modelFamilies.length === 0 && models.length > 0 && (
            <Text size="caption" color="subtle">
              No models match “{modelSearch}”.
            </Text>
          )}
        </Stack>
      </RadioGroup>
    </Stack>
  );
}

function ModelRows({
  models,
  selectedId,
  onSelect,
  disabled,
}: {
  models: ModelObject[];
  selectedId: string;
  onSelect: (id: string) => void;
  disabled: boolean;
}) {
  return (
    <Stack gap="snug">
      {models.map((m) => (
        <OptionRow
          key={m.id}
          title={m.display_name || m.id}
          detail={`${m.owned_by} · ${m.id}`}
          meta={formatPrice(m.pricing) ?? undefined}
          selected={selectedId === m.id}
          disabled={disabled}
          onSelect={() => onSelect(m.id)}
          unavailable={m.status === 'unavailable' ? 'Not reachable' : undefined}
          control={
            <RadioGroupItem value={m.id} aria-label={m.display_name || m.id} disabled={disabled} />
          }
        />
      ))}
    </Stack>
  );
}
