'use client';

/** @tier 2 — keelgate-domain-aware: governed model selection (family groups, pricing, threshold search). Used by: agents builder, agents configuration, model-gateway routes (planned). */

import { useMemo, useState, type ReactNode } from 'react';
import {
  Input,
  RadioGroup,
  RadioGroupItem,
  SegmentedControl,
  Stack,
  Text,
  SectionLabel,
} from '@keelgate/hades';
import type { ModelObject, ReasoningEffort } from '@keelgate/shared/api';
import { EFFORT_LABELS, effortForModel } from '@keelgate/shared/reasoning-effort';
import { Branded } from './brand-mark';
import { OptionRow } from './option-row';
import { ScrollRow } from './scroll-row';

function formatPrice(pricing?: {
  effective_input_cost_per_1m?: number;
  effective_output_cost_per_1m?: number;
}) {
  if (!pricing) return null;
  const inp = pricing.effective_input_cost_per_1m;
  const out = pricing.effective_output_cost_per_1m;
  if (inp == null || out == null) return null;
  const f = (n: number) => (Number.isInteger(n) ? String(n) : n.toFixed(2).replace(/0$/, ''));
  return `$${f(inp)} / $${f(out)} per 1M tokens`;
}

// A list longer than this gets a filter box.
const MODEL_SEARCH_THRESHOLD = 8;

/** The vendors' own spelling; another family gets a capital letter. */
const VENDORS: Record<string, string> = { openai: 'OpenAI', deepseek: 'DeepSeek' };
const vendorName = (family: string) =>
  VENDORS[family] ?? `${family.charAt(0).toUpperCase()}${family.slice(1)}`;

/** The effort of a picker that offers one. `''` is the model's default. */
export interface EffortChoice {
  value: ReasoningEffort | '';
  onChange: (effort: ReasoningEffort | '') => void;
  /** Leaves "Model default" out for this model, where it cannot be asked for. */
  noDefaultFor?: string | undefined;
}

const nameOf = (model: ModelObject) => model.display_name || model.id;

export function ModelPicker({
  models,
  value,
  onChange,
  effort,
  first,
}: {
  models: ModelObject[];
  value: string;
  onChange: (id: string) => void;
  /** Offers the levels of the chosen model under its row. */
  effort?: EffortChoice | undefined;
  /** A model listed above the families under its own heading, such as an agent's own. */
  first?: { id: string; label: string } | undefined;
}) {
  const [modelSearch, setModelSearch] = useState('');
  // Said after a change of model took the chosen level away, until the next choice.
  const [reset, setReset] = useState<{ modelId: string; text: string } | null>(null);
  const resetText = reset?.modelId === value ? reset.text : '';

  const chooseModel = (id: string) => {
    if (effort && id !== value) {
      const model = models.find((m) => m.id === id);
      const next = effortForModel(effort.value, model);
      setReset(
        model && next.dropped
          ? {
              modelId: id,
              text: `${nameOf(model)} does not take ${EFFORT_LABELS[next.dropped]} effort, so it is back to the model default.`,
            }
          : null,
      );
      if (next.effort !== effort.value) effort.onChange(next.effort);
    }
    onChange(id);
  };

  const chooseEffort = (level: ReasoningEffort | '') => {
    setReset(null);
    effort?.onChange(level);
  };

  const under = (model: ModelObject) =>
    effort && (
      <Effort
        model={model}
        value={effort.value}
        onChange={chooseEffort}
        reset={resetText}
        noDefault={effort.noDefaultFor === model.id}
      />
    );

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
      if (m.id === first?.id) continue;
      const family = m.family || 'other';
      const list = byFamily.get(family);
      if (list) list.push(m);
      else byFamily.set(family, [m]);
    }
    return [...byFamily.entries()].sort(([a], [b]) => a.localeCompare(b));
  }, [models, modelSearch, first?.id]);
  const lead = models.find((m) => m.id === first?.id);

  return (
    <Stack gap="cozy">
      {models.length > MODEL_SEARCH_THRESHOLD && (
        <Input
          value={modelSearch}
          onChange={(e) => setModelSearch(e.target.value)}
          placeholder="Filter models by name, id, or provider…"
          aria-label="Filter models"
        />
      )}

      <RadioGroup value={value} onValueChange={chooseModel} aria-label="Model">
        <Stack gap="cozy">
          {lead && (
            <Stack gap="snug">
              <Branded name={lead.family}>
                <SectionLabel>{first!.label}</SectionLabel>
              </Branded>
              <ModelRows models={[lead]} selectedId={value} onSelect={chooseModel} under={under} />
            </Stack>
          )}
          {modelFamilies.map(([family, familyModels]) => (
            <Stack key={family} gap="snug">
              <Branded name={family}>
                <SectionLabel>{vendorName(family)}</SectionLabel>
              </Branded>
              <ModelRows
                models={familyModels}
                selectedId={value}
                onSelect={chooseModel}
                under={under}
              />
            </Stack>
          ))}
          {modelFamilies.length === 0 && !lead && models.length > 0 && (
            <Text size="caption" color="subtle">
              No models match “{modelSearch}”.
            </Text>
          )}
        </Stack>
      </RadioGroup>
      {/* Always there, so a screen reader hears the text arrive; the eye reads it under the row. */}
      {effort && (
        <Stack role="status" style={HEARD_ONLY}>
          {resetText}
        </Stack>
      )}
    </Stack>
  );
}

const HEARD_ONLY = {
  position: 'absolute',
  width: 1,
  height: 1,
  overflow: 'hidden',
  clipPath: 'inset(50%)',
  whiteSpace: 'nowrap',
} as const;

/** The levels of the chosen model, and why there is nothing chosen when that needs saying. */
function Effort({
  model,
  value,
  onChange,
  reset,
  noDefault,
}: {
  model: ModelObject;
  value: ReasoningEffort | '';
  onChange: (effort: ReasoningEffort | '') => void;
  reset: string;
  noDefault: boolean;
}) {
  const levels = model.reasoning_efforts ?? [];
  if (levels.length === 0 && !reset) return null;
  // An agent may be saved with a level its model does not take: the API accepts it.
  const unknown = levels.length > 0 && value !== '' && !levels.includes(value);
  return (
    <Stack gap="snug" paddingInline="cozy" paddingBlock="snug" data-slot="model-effort">
      {levels.length > 0 && (
        <>
          <Text as="span" size="caption" color="muted">
            Effort
          </Text>
          <ScrollRow>
            <SegmentedControl
              aria-label="Effort"
              value={value}
              onChange={(level) => onChange(level as ReasoningEffort | '')}
              options={[
                ...(noDefault ? [] : [{ value: '', label: 'Model default' }]),
                ...levels.map((level) => ({ value: level, label: EFFORT_LABELS[level] })),
              ]}
            />
          </ScrollRow>
          <Text size="caption" color="subtle">
            More effort means more thinking, more time and more tokens.
          </Text>
        </>
      )}
      {reset && (
        <Text size="caption" color="muted" aria-hidden>
          {reset}
        </Text>
      )}
      {unknown && (
        <Text size="caption" color="muted">
          This model does not take {EFFORT_LABELS[value]} effort. Choose another level.
        </Text>
      )}
    </Stack>
  );
}

function ModelRows({
  models,
  selectedId,
  onSelect,
  under,
}: {
  models: ModelObject[];
  selectedId: string;
  onSelect: (id: string) => void;
  /** What the chosen row opens to. */
  under: (model: ModelObject) => ReactNode;
}) {
  return (
    <Stack gap="snug">
      {models.map((m) => (
        <OptionRow
          key={m.id}
          title={m.display_name || m.id}
          // Under the name, where it cannot squeeze the name on a phone.
          detail={
            <Stack direction="horizontal" gap="snug" wrap>
              {[m.owned_by, m.id, formatPrice(m.pricing)].filter(Boolean).map((part) => (
                <Text key={part} as="span" size="caption" color="muted">
                  {part}
                </Text>
              ))}
            </Stack>
          }
          selected={selectedId === m.id}
          onSelect={() => onSelect(m.id)}
          unavailable={m.status === 'unavailable' ? 'Not reachable' : undefined}
          control={<RadioGroupItem value={m.id} aria-label={m.display_name || m.id} />}
        >
          {selectedId === m.id && under(m)}
        </OptionRow>
      ))}
    </Stack>
  );
}
