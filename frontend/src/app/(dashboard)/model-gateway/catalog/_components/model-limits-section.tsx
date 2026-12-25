'use client';

/** @tier 3 — catalog-scoped. Promote to src/components/ if a second feature needs this. */
import { useState } from 'react';
import { Alert, Button, FormField, Input, Stack, Text } from '@keelgate/hades';
import { PermissionHint, useIsDesktop } from '@keelgate/components';
import { useHasScope } from '../../../_components/permissions-provider';
import type { ProviderModel } from '../_types/catalog';
import { changeProviderModel, type ModelLimits } from '../_utils/providers-api';

const MAX_LIMIT = 100_000_000;

/** The number in a field, null for an empty one, undefined for what is no limit. */
function limitIn(text: string): number | null | undefined {
  if (!text.trim()) return null;
  const n = Number(text);
  return Number.isInteger(n) && n > 0 && n <= MAX_LIMIT ? n : undefined;
}

interface ModelLimitsSectionProps {
  model: ProviderModel;
  onSaved: (limits: ModelLimits) => void;
}

/** The limits of a model, which an admin can set where none is known or a wrong one is. */
export function ModelLimitsSection({ model, onSaved }: ModelLimitsSectionProps) {
  const isDesktop = useIsDesktop();
  const canWrite = useHasScope('platform:catalog:write');
  const [context, setContext] = useState(String(model.ownContextWindow ?? ''));
  const [output, setOutput] = useState(String(model.ownMaxOutputTokens ?? ''));
  const [state, setState] = useState<'idle' | 'saving' | 'saved'>('idle');
  const [error, setError] = useState<string | null>(null);

  async function save() {
    const limits = { context_window: limitIn(context), max_output_tokens: limitIn(output) };
    const { context_window, max_output_tokens } = limits;
    if (context_window === undefined || max_output_tokens === undefined) {
      setError('Enter each limit as a whole number of tokens, 100,000,000 at most.');
      return;
    }
    setState('saving');
    setError(null);
    const res = await changeProviderModel(model.provider, model.modelId, {
      context_window,
      max_output_tokens,
    });
    if (!res.ok) {
      setState('idle');
      setError(res.message);
      return;
    }
    setState('saved');
    onSaved({ context_window, max_output_tokens });
  }

  const field = (label: string, value: string, set: (text: string) => void, known?: number) => (
    <FormField label={label}>
      <Input
        inputMode="numeric"
        value={value}
        placeholder={known ? String(known) : 'Not known'}
        disabled={!canWrite || state === 'saving'}
        onChange={(e) => {
          set(e.target.value);
          setState('idle');
          setError(null);
        }}
      />
    </FormField>
  );

  return (
    <Stack gap="snug" role="group" aria-label="Limits set by an admin">
      <Text size="supporting" weight="emphasis">
        Limits set by an admin
      </Text>
      <Text size="caption" color="muted">
        Agents plan long conversations with them. Leave a field empty to use the known limit.
      </Text>
      {field('Context window, tokens', context, setContext, model.contextWindow)}
      {field('Longest answer, tokens', output, setOutput, model.maxOutputTokens)}
      {error && <Alert variant="error">{error}</Alert>}
      <Stack direction="horizontal" align="center" gap="snug">
        <PermissionHint allowed={canWrite} action="change the model catalog">
          <Button
            variant="outline"
            size={isDesktop ? 'sm' : 'lg'}
            disabled={!canWrite || state === 'saving'}
            onClick={() => void save()}
          >
            {state === 'saving' ? 'Saving…' : 'Save limits'}
          </Button>
        </PermissionHint>
        <Text size="caption" color="muted" role="status">
          {state === 'saved' ? 'Saved.' : ''}
        </Text>
      </Stack>
    </Stack>
  );
}
