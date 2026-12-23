'use client';

/**
 * @tier 3 — catalog-scoped. Promote to src/components/ if a second feature needs this.
 *
 * The provider model's detail dialog: what it is, the synced price, and the platform's price
 * override. Opened from a row of the provider catalog.
 */
import { useState, useCallback } from 'react';
import {
  Alert,
  Button,
  FactList,
  FormField,
  Input,
  Modal,
  ModalBody,
  ModalFooter,
  ModalHeader,
  Stack,
  Text,
  Toggle,
} from '@keelgate/hades';
import type { Fact } from '@keelgate/hades';
import { LocalTime, PermissionHint, useIsDesktop, Branded } from '@keelgate/components';
import { ApiRoute } from '@keelgate/lib/routing';
import { priceLines } from '../../_components/price-format';
import type { ProviderModel } from '../_types/catalog';
import { useHasScope } from '../../../_components/permissions-provider';
import { providerTitle } from '../_utils/catalog-constants';
import { syncedPricing } from '../_utils/entry-pricing';

// ── Detail overlay ────────────────────────────────────────────────────────────

interface PricingOverlayProps {
  model: ProviderModel;
  open: boolean;
  onClose: () => void;
  onModelChange: (m: ProviderModel) => void;
  onToggleEnabled: (provider: string, modelId: string, enabled: boolean) => Promise<void>;
}

export function PricingOverlay({
  model,
  open,
  onClose,
  onModelChange,
  onToggleEnabled,
}: PricingOverlayProps) {
  const isDesktop = useIsDesktop();
  const buttonSize = isDesktop ? 'sm' : 'lg';
  const canWrite = useHasScope('platform:catalog:write');
  const [inputOverride, setInputOverride] = useState(
    model.pricing?.override_input_cost_per_1m != null
      ? String(model.pricing.override_input_cost_per_1m)
      : '',
  );
  const [outputOverride, setOutputOverride] = useState(
    model.pricing?.override_output_cost_per_1m != null
      ? String(model.pricing.override_output_cost_per_1m)
      : '',
  );
  const [saving, setSaving] = useState(false);
  const [clearing, setClearing] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const handleSaveOverride = useCallback(async () => {
    const inp = inputOverride.trim() !== '' ? parseFloat(inputOverride) : undefined;
    const out = outputOverride.trim() !== '' ? parseFloat(outputOverride) : undefined;

    if ((inp !== undefined && isNaN(inp)) || (out !== undefined && isNaN(out))) {
      setError('Enter each price as a number.');
      return;
    }
    if (inp === undefined && out === undefined) {
      setError('Enter an input or an output price.');
      return;
    }

    setSaving(true);
    setError(null);
    try {
      const body: Record<string, number> = {};
      if (inp !== undefined) body.input_cost_per_1m = inp;
      if (out !== undefined) body.output_cost_per_1m = out;

      const res = await fetch(ApiRoute.catalogPricingOverride.PUT(model.provider, model.modelId), {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(body),
      });
      if (!res.ok) {
        const b = (await res.json().catch(() => ({}))) as { message?: string };
        throw new Error(b.message ?? `Request failed (${res.status})`);
      }
      onModelChange({
        ...model,
        pricing: model.pricing
          ? {
              ...model.pricing,
              override_input_cost_per_1m: inp ?? model.pricing.override_input_cost_per_1m,
              override_output_cost_per_1m: out ?? model.pricing.override_output_cost_per_1m,
              effective_input_cost_per_1m: inp ?? model.pricing.effective_input_cost_per_1m,
              effective_output_cost_per_1m: out ?? model.pricing.effective_output_cost_per_1m,
              has_override: true,
            }
          : undefined,
      });
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'The price was not saved.');
    } finally {
      setSaving(false);
    }
  }, [inputOverride, outputOverride, model, onModelChange, onClose]);

  const handleClearOverride = useCallback(async () => {
    setClearing(true);
    setError(null);
    try {
      const res = await fetch(
        ApiRoute.catalogPricingOverride.DELETE(model.provider, model.modelId),
        { method: 'DELETE' },
      );
      if (!res.ok) {
        const b = (await res.json().catch(() => ({}))) as { message?: string };
        throw new Error(b.message ?? `Request failed (${res.status})`);
      }
      setInputOverride('');
      setOutputOverride('');
      onModelChange({
        ...model,
        pricing: model.pricing
          ? {
              ...model.pricing,
              override_input_cost_per_1m: null,
              override_output_cost_per_1m: null,
              override_cache_read_cost_per_1m: null,
              override_cache_write_cost_per_1m: null,
              effective_input_cost_per_1m: model.pricing.synced_input_cost_per_1m,
              effective_output_cost_per_1m: model.pricing.synced_output_cost_per_1m,
              has_override: false,
            }
          : undefined,
      });
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'The price was not removed.');
    } finally {
      setClearing(false);
    }
  }, [model, onModelChange, onClose]);

  const p = model.pricing;
  // The switch applies at once, so it stands with the facts and not between the fields and Save.
  const enabled: Fact = {
    label: 'Enabled',
    value: (
      <PermissionHint allowed={canWrite} action="change the model catalog">
        <Toggle
          checked={model.enabled}
          onChange={(v) => void onToggleEnabled(model.provider, model.modelId, v)}
          disabled={!canWrite}
          aria-label={`Enable ${model.modelId}`}
        />
      </PermissionHint>
    ),
  };
  const facts: Fact[] = [
    {
      label: 'Provider',
      value: <Branded name={model.provider}>{providerTitle(model.provider)}</Branded>,
    },
    { label: 'Model ID', value: model.modelId, mono: true, copy: model.modelId },
    ...(model.family ? [{ label: 'Family', value: model.family }] : []),
    ...(model.capabilities.length > 0
      ? [{ label: 'Capabilities', value: model.capabilities.join(', ') }]
      : []),
    ...(p
      ? [
          { label: 'Last synced', value: <LocalTime at={p.last_synced_at} /> },
          {
            label: 'Synced price',
            value: (
              <Stack gap="none">
                {priceLines(syncedPricing(p)).map((line) => (
                  <Text key={line} as="span" size="supporting" tabular>
                    {line}
                  </Text>
                ))}
              </Stack>
            ),
          },
        ]
      : []),
    enabled,
  ];

  return (
    <Modal open={open} onClose={onClose} size="sm">
      <ModalHeader title={model.displayName || model.modelId} />
      <ModalBody>
        <Stack gap="comfortable">
          <FactList facts={facts} />
          {!p && (
            <Alert variant="warning">
              <Text size="supporting">
                This model has no price yet. It must be in the pricing catalog before a price can be
                set here.
              </Text>
            </Alert>
          )}

          {/* Override inputs */}
          <Stack gap="snug">
            <Text size="supporting" weight="emphasis">
              Price set by an admin
            </Text>
            <FormField id="input-price" label="Input, USD per 1M tokens">
              <Input
                id="input-price"
                type="number"
                value={inputOverride}
                onChange={(e) => setInputOverride(e.target.value)}
                placeholder={p ? String(p.synced_input_cost_per_1m) : '0.00'}
                min="0"
                step="0.01"
                disabled={saving || clearing}
              />
            </FormField>
            <FormField id="output-price" label="Output, USD per 1M tokens">
              <Input
                id="output-price"
                type="number"
                value={outputOverride}
                onChange={(e) => setOutputOverride(e.target.value)}
                placeholder={p ? String(p.synced_output_cost_per_1m) : '0.00'}
                min="0"
                step="0.01"
                disabled={saving || clearing}
              />
            </FormField>
            {error && <Alert variant="error">{error}</Alert>}
          </Stack>
        </Stack>
      </ModalBody>
      <ModalFooter>
        <Stack direction="horizontal" gap="snug" justify="between" grow wrap>
          {p?.has_override ? (
            <PermissionHint allowed={canWrite} action="change the model catalog">
              <Button
                variant="outline"
                size={buttonSize}
                onClick={() => void handleClearOverride()}
                disabled={!canWrite || clearing || saving}
              >
                {clearing ? 'Removing…' : 'Use the synced price'}
              </Button>
            </PermissionHint>
          ) : (
            <Stack />
          )}
          <Stack direction="horizontal" gap="snug">
            <Button
              variant="outline"
              size={buttonSize}
              onClick={onClose}
              disabled={saving || clearing}
            >
              Cancel
            </Button>
            <PermissionHint allowed={canWrite} action="change the model catalog">
              <Button
                variant="default"
                size={buttonSize}
                onClick={() => void handleSaveOverride()}
                disabled={!canWrite || saving || clearing || !p}
              >
                {saving ? 'Saving…' : 'Save'}
              </Button>
            </PermissionHint>
          </Stack>
        </Stack>
      </ModalFooter>
    </Modal>
  );
}
