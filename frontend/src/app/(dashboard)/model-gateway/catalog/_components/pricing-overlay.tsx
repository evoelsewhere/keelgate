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
  Icon,
  Input,
  Modal,
  ModalBody,
  ModalFooter,
  ModalHeader,
  Stack,
  Text,
  Toggle,
} from '@keelgate/hades';
import { LocalTime, PermissionHint, useIsDesktop } from '@keelgate/components';
import { fmtCost } from '@keelgate/utils';
import { ApiRoute } from '@keelgate/lib/routing';
import { BadgeList } from '../../_components/badge-list';
import type { ProviderModel, PricingEntry } from '../_types/catalog';
import { useHasScope } from '../../../_components/permissions-provider';
import { ProviderBadge } from './provider-badge';

export function hasTokenPricing(pricing: PricingEntry): boolean {
  return pricing.effective_input_cost_per_1m > 0 || pricing.effective_output_cost_per_1m > 0;
}

export function hasNonTokenPricing(pricing: PricingEntry): boolean {
  return (
    (pricing.synced_image_input_cost_per_image ?? 0) > 0 ||
    (pricing.synced_image_output_cost_per_image ?? 0) > 0 ||
    (pricing.synced_request_input_cost ?? 0) > 0 ||
    (pricing.synced_request_output_cost ?? 0) > 0 ||
    (pricing.synced_second_input_cost ?? 0) > 0 ||
    (pricing.synced_second_output_cost ?? 0) > 0 ||
    (pricing.synced_audio_input_cost_per_1m ?? 0) > 0 ||
    (pricing.synced_audio_output_cost_per_1m ?? 0) > 0
  );
}

// ── Non-token pricing rows ────────────────────────────────────────────────────

function NonTokenPricingRows({ pricing }: { pricing: PricingEntry }) {
  const dims: Array<{ label: string; value: number }> = [];
  if ((pricing.synced_image_input_cost_per_image ?? 0) > 0)
    dims.push({ label: 'Image input /image', value: pricing.synced_image_input_cost_per_image! });
  if ((pricing.synced_image_output_cost_per_image ?? 0) > 0)
    dims.push({ label: 'Image output /image', value: pricing.synced_image_output_cost_per_image! });
  if ((pricing.synced_request_input_cost ?? 0) > 0)
    dims.push({ label: 'Request input', value: pricing.synced_request_input_cost! });
  if ((pricing.synced_request_output_cost ?? 0) > 0)
    dims.push({ label: 'Request output', value: pricing.synced_request_output_cost! });
  if ((pricing.synced_second_input_cost ?? 0) > 0)
    dims.push({ label: 'Per-second input', value: pricing.synced_second_input_cost! });
  if ((pricing.synced_second_output_cost ?? 0) > 0)
    dims.push({ label: 'Per-second output', value: pricing.synced_second_output_cost! });
  if ((pricing.synced_audio_input_cost_per_1m ?? 0) > 0)
    dims.push({ label: 'Audio input /1M', value: pricing.synced_audio_input_cost_per_1m! });
  if ((pricing.synced_audio_output_cost_per_1m ?? 0) > 0)
    dims.push({ label: 'Audio output /1M', value: pricing.synced_audio_output_cost_per_1m! });

  if (dims.length === 0) return null;
  return (
    <>
      {dims.map(({ label, value }) => (
        <Stack key={label} direction="horizontal" align="center" justify="between">
          <Text size="supporting" color="muted">
            {label}
          </Text>
          <Text size="supporting" mono>
            {fmtCost(value)}
          </Text>
        </Stack>
      ))}
    </>
  );
}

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
      setError('Override prices must be valid numbers.');
      return;
    }
    if (inp === undefined && out === undefined) {
      setError('At least one override price field is required.');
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
      setError(err instanceof Error ? err.message : 'Failed to save override.');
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
      setError(err instanceof Error ? err.message : 'Failed to clear override.');
    } finally {
      setClearing(false);
    }
  }, [model, onModelChange, onClose]);

  const p = model.pricing;
  const hasCachePricing =
    p &&
    ((p.synced_cache_read_cost_per_1m ?? 0) > 0 || (p.synced_cache_write_cost_per_1m ?? 0) > 0);

  return (
    <Modal open={open} onClose={onClose} size="sm">
      <ModalHeader title={model.displayName || model.modelId} />
      <ModalBody>
        <Stack gap="comfortable">
          {/* Read-only metadata */}
          <Stack gap="snug">
            <Stack direction="horizontal" align="center" justify="between" gap="snug" wrap>
              <Text size="supporting" color="muted">
                Provider
              </Text>
              <ProviderBadge provider={model.provider} />
            </Stack>
            <Stack direction="horizontal" align="center" justify="between" gap="snug" wrap>
              <Text size="supporting" color="muted">
                Model ID
              </Text>
              <Text size="supporting" mono>
                {model.modelId}
              </Text>
            </Stack>
            {model.family && (
              <Stack direction="horizontal" align="center" justify="between" gap="snug" wrap>
                <Text size="supporting" color="muted">
                  Family
                </Text>
                <Text size="supporting" mono>
                  {model.family}
                </Text>
              </Stack>
            )}
            {model.capabilities.length > 0 && (
              <Stack direction="horizontal" align="center" justify="between" gap="snug" wrap>
                <Text size="supporting" color="muted">
                  Capabilities
                </Text>
                <BadgeList values={model.capabilities} maxRows={2} />
              </Stack>
            )}
          </Stack>

          {/* Pricing metadata */}
          {p ? (
            <Stack gap="snug">
              <Stack direction="horizontal" align="center" justify="between" gap="snug" wrap>
                <Text size="supporting" color="muted">
                  Last synced
                </Text>
                <Text size="supporting" color="muted">
                  <LocalTime at={p.last_synced_at} />
                </Text>
              </Stack>
              {hasTokenPricing(p) && (
                <>
                  <Stack direction="horizontal" align="center" justify="between" gap="snug" wrap>
                    <Text size="supporting" color="muted">
                      Synced input /1M
                    </Text>
                    <Text size="supporting" mono>
                      {fmtCost(p.synced_input_cost_per_1m)}
                    </Text>
                  </Stack>
                  <Stack direction="horizontal" align="center" justify="between" gap="snug" wrap>
                    <Text size="supporting" color="muted">
                      Synced output /1M
                    </Text>
                    <Text size="supporting" mono>
                      {fmtCost(p.synced_output_cost_per_1m)}
                    </Text>
                  </Stack>
                </>
              )}
              <NonTokenPricingRows pricing={p} />
            </Stack>
          ) : (
            <Alert variant="warning">
              <Icon name="alert-circle" size="2xs" color="status-degraded" />
              <Text size="caption" color="muted">
                No pricing data available. This model must appear in the pricing catalog before
                overrides can be set.
              </Text>
            </Alert>
          )}

          {/* Cache pricing (only when non-zero) */}
          {hasCachePricing && (
            <Stack gap="snug">
              <Text size="supporting" weight="emphasis">
                Cache pricing
              </Text>
              {(p!.synced_cache_read_cost_per_1m ?? 0) > 0 && (
                <Stack direction="horizontal" align="center" justify="between" gap="snug" wrap>
                  <Text size="supporting" color="muted">
                    Cache read /1M
                  </Text>
                  <Text size="supporting" mono>
                    {fmtCost(p?.synced_cache_read_cost_per_1m ?? 0)}
                  </Text>
                </Stack>
              )}
              {(p!.synced_cache_write_cost_per_1m ?? 0) > 0 && (
                <Stack direction="horizontal" align="center" justify="between" gap="snug" wrap>
                  <Text size="supporting" color="muted">
                    Cache write /1M
                  </Text>
                  <Text size="supporting" mono>
                    {fmtCost(p?.synced_cache_write_cost_per_1m ?? 0)}
                  </Text>
                </Stack>
              )}
            </Stack>
          )}

          {/* Override inputs */}
          <Stack gap="snug">
            <Text size="supporting" weight="emphasis">
              Price overrides
            </Text>
            <Stack gap="snug">
              <Text size="caption" color="muted">
                Input /1M tokens (USD)
              </Text>
              <Input
                type="number"
                value={inputOverride}
                onChange={(e) => setInputOverride(e.target.value)}
                placeholder={p ? String(p.synced_input_cost_per_1m) : '0.00'}
                min="0"
                step="0.01"
                disabled={saving || clearing}
              />
            </Stack>
            <Stack gap="snug">
              <Text size="caption" color="muted">
                Output /1M tokens (USD)
              </Text>
              <Input
                type="number"
                value={outputOverride}
                onChange={(e) => setOutputOverride(e.target.value)}
                placeholder={p ? String(p.synced_output_cost_per_1m) : '0.00'}
                min="0"
                step="0.01"
                disabled={saving || clearing}
              />
            </Stack>
            {error && <Alert variant="error">{error}</Alert>}
          </Stack>

          {/* Enable/disable toggle */}
          <Stack direction="horizontal" align="center" justify="between" gap="snug" wrap>
            <Text size="supporting" color="muted">
              Enabled
            </Text>
            <PermissionHint allowed={canWrite} action="change the model catalog">
              <Toggle
                checked={model.enabled}
                onChange={(v) => void onToggleEnabled(model.provider, model.modelId, v)}
                disabled={!canWrite}
                aria-label={`Enable ${model.modelId}`}
              />
            </PermissionHint>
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
                {clearing ? 'Clearing…' : 'Clear override'}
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
                {saving ? 'Saving…' : 'Save override'}
              </Button>
            </PermissionHint>
          </Stack>
        </Stack>
      </ModalFooter>
    </Modal>
  );
}
