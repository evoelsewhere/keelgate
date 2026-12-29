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
  ModalColumns,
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
import type { PricingEntry, ProviderModel } from '../_types/catalog';
import { useHasScope } from '../../../_components/permissions-provider';
import { providerTitle } from '../_utils/catalog-constants';
import type { ModelLimits } from '../_utils/providers-api';
import { ModelLimitsSection } from './model-limits-section';
import { syncedPricing, withOwnPrices } from '../_utils/entry-pricing';

// ── Detail overlay ────────────────────────────────────────────────────────────

interface PricingOverlayProps {
  model: ProviderModel;
  open: boolean;
  onClose: () => void;
  /** The model's price after a save, for the list. */
  onPricing: (pricing: PricingEntry | undefined) => void;
  onToggleEnabled: (provider: string, modelId: string, enabled: boolean) => Promise<void>;
  onLimits: (limits: ModelLimits) => void;
}

export function PricingOverlay({
  model,
  open,
  onClose,
  onPricing,
  onToggleEnabled,
  onLimits,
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
    const inp = inputOverride.trim() !== '' ? parseFloat(inputOverride) : null;
    const out = outputOverride.trim() !== '' ? parseFloat(outputOverride) : null;

    if ((inp !== null && isNaN(inp)) || (out !== null && isNaN(out))) {
      setError('Enter each price as a number.');
      return;
    }
    // An emptied field clears its price. One that was empty before is not sent.
    const body: Record<string, number | null> = {};
    if (inp !== null || model.pricing?.override_input_cost_per_1m != null) {
      body.input_cost_per_1m = inp;
    }
    if (out !== null || model.pricing?.override_output_cost_per_1m != null) {
      body.output_cost_per_1m = out;
    }
    if (Object.keys(body).length === 0) {
      setError('Enter an input or an output price.');
      return;
    }

    setSaving(true);
    setError(null);
    try {
      const res = await fetch(ApiRoute.catalogPricingOverride.PUT(model.provider, model.modelId), {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(body),
      });
      if (!res.ok) {
        const b = (await res.json().catch(() => ({}))) as { message?: string };
        throw new Error(b.message ?? `Request failed (${res.status})`);
      }
      onPricing(model.pricing && withOwnPrices(model.pricing, inp, out));
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'The price was not saved.');
    } finally {
      setSaving(false);
    }
  }, [inputOverride, outputOverride, model, onPricing, onClose]);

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
      onPricing(
        model.pricing &&
          withOwnPrices(
            {
              ...model.pricing,
              override_cache_read_cost_per_1m: null,
              override_cache_write_cost_per_1m: null,
            },
            null,
            null,
          ),
      );
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'The price was not removed.');
    } finally {
      setClearing(false);
    }
  }, [model, onPricing, onClose]);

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
    <Modal open={open} onClose={onClose} size="wide">
      <ModalHeader title={model.displayName || model.modelId} />
      <ModalBody>
        {/* What the model is stands beside what an admin sets. */}
        <ModalColumns>
          <Stack gap="comfortable">
            <FactList facts={facts} />
            {!p && (
              <Alert variant="warning">
                <Text size="supporting">
                  This model has no price yet. It must be in the pricing catalog before a price can
                  be set here.
                </Text>
              </Alert>
            )}
          </Stack>
          <Stack gap="comfortable">
            {/* Override inputs */}
            <Stack gap="snug">
              <Text size="supporting" weight="emphasis">
                Price set by an admin
              </Text>
              <Text size="caption" color="muted">
                Leave a field empty to use its synced price.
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
            {model.capabilities.includes('chat') && (
              <ModelLimitsSection model={model} onSaved={onLimits} />
            )}
          </Stack>
        </ModalColumns>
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
                {saving ? 'Saving…' : 'Save price'}
              </Button>
            </PermissionHint>
          </Stack>
        </Stack>
      </ModalFooter>
    </Modal>
  );
}
