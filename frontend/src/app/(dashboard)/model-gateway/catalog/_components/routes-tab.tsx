'use client';

import { useState, useRef } from 'react';
import {
  Button,
  DragCard,
  Icon,
  Grid,
  Input,
  NativeSelect,
  Output,
  RadioCard,
  RadioGroup,
  Stack,
  StepDot,
  Text,
  Toggle,
} from '@keelgate/hades';
import { useIsDesktop } from '@keelgate/components';
import { fmtCost } from '@keelgate/utils';
import { StatusLabel } from '../../_components/status-label';
import type { VirtualModel, ProviderModel, Provider, RouteTarget } from '../_types/catalog';
import { providerTitle } from '../_utils/catalog-constants';

interface RoutesTabProps {
  model: VirtualModel;
  onChange: (m: VirtualModel) => void;
  providerModels: ProviderModel[];
  // providers are the registered and discovered providers a route may target.
  providers: Provider[];
  /** Shows the routes read-only, for a model managed in git. */
  disabled?: boolean;
}

const STRATEGIES = [
  {
    value: 'priority' as const,
    label: 'Priority / Failover',
    desc: 'Try routes in order. Move to next on failure.',
    iconName: 'arrow-up-down' as const,
  },
  {
    value: 'weighted' as const,
    label: 'Weighted Split',
    desc: 'Distribute traffic by percentage across routes.',
    iconName: 'route' as const,
  },
  {
    value: 'lowest_cost' as const,
    label: 'Lowest Cost',
    desc: 'Always route to the cheapest available provider.',
    iconName: 'dollar-sign' as const,
  },
];

export function RoutesTab({
  model,
  onChange,
  providerModels,
  providers,
  disabled = false,
}: RoutesTabProps) {
  // From 768 px the panel is wide enough for the route's controls to sit beside its fields.
  const isDesktop = useIsDesktop();

  // A saved route keeps its provider selectable even after it is unregistered.
  function providerOptions(current: Provider): Provider[] {
    return providers.includes(current) ? providers : [current, ...providers];
  }

  function modelsForProvider(provider: Provider): ProviderModel[] {
    return providerModels.filter((m) => m.provider === provider);
  }

  const dragIdx = useRef<number | null>(null);
  const [draggingIdx, setDraggingIdx] = useState<number | null>(null);
  const [overIdx, setOverIdx] = useState<number | null>(null);

  function updateRoute(idx: number, patch: Partial<RouteTarget>) {
    onChange({
      ...model,
      routes: model.routes.map((r, i) => (i === idx ? { ...r, ...patch } : r)),
    });
  }

  /** Moves a route and renumbers the priorities, for the drag and for the move buttons. */
  function moveRoute(from: number, to: number) {
    if (from === to || to < 0 || to >= model.routes.length) return;
    const routes = [...model.routes];
    const [moved] = routes.splice(from, 1);
    routes.splice(to, 0, moved);
    onChange({ ...model, routes: routes.map((r, i) => ({ ...r, priority: i + 1 })) });
  }

  function handleDragStart(idx: number) {
    dragIdx.current = idx;
    setDraggingIdx(idx);
  }

  function handleDragOver(e: React.DragEvent, idx: number) {
    e.preventDefault();
    setOverIdx(idx);
  }

  function handleDragLeave() {
    setOverIdx(null);
  }

  function handleDrop(targetIdx: number) {
    const from = dragIdx.current;
    dragIdx.current = null;
    setDraggingIdx(null);
    setOverIdx(null);
    if (from !== null) moveRoute(from, targetIdx);
  }

  function handleDragEnd() {
    dragIdx.current = null;
    setDraggingIdx(null);
    setOverIdx(null);
  }

  const weightTotal = model.routes.reduce((s, r) => s + r.weight, 0);

  /** The route's own controls: weight, order, on/off and remove. */
  function routeControls(route: RouteTarget, idx: number) {
    const touchSize = isDesktop ? 'icon-sm' : 'icon';
    return (
      <Stack direction="horizontal" align="center" justify="end" gap="snug" wrap>
        {model.strategy === 'weighted' && (
          <Stack direction="horizontal" align="center" gap="tight">
            <Stack asChild maxWidth="form-field-sm">
              <Input
                type="number"
                disabled={disabled}
                value={route.weight}
                min={0}
                max={100}
                aria-label={`Weight of route ${idx + 1}`}
                onChange={(e) => updateRoute(idx, { weight: parseInt(e.target.value) || 0 })}
              />
            </Stack>
            <Text size="caption" color="muted">
              %
            </Text>
          </Stack>
        )}
        <Stack direction="horizontal" align="center" gap="tight">
          {model.strategy === 'priority' && (
            <>
              <Button
                variant="ghost"
                size={touchSize}
                disabled={disabled || idx === 0}
                aria-label={`Move route ${idx + 1} up`}
                onClick={() => moveRoute(idx, idx - 1)}
              >
                <Icon name="arrow-up" size="2xs" />
              </Button>
              <Button
                variant="ghost"
                size={touchSize}
                disabled={disabled || idx === model.routes.length - 1}
                aria-label={`Move route ${idx + 1} down`}
                onClick={() => moveRoute(idx, idx + 1)}
              >
                <Icon name="arrow-down" size="2xs" />
              </Button>
            </>
          )}
          <Toggle
            checked={route.enabled}
            disabled={disabled}
            aria-label={`Enable route ${idx + 1}`}
            onChange={(v) => updateRoute(idx, { enabled: v })}
          />
          <Button
            variant="ghost"
            size={touchSize}
            disabled={disabled}
            onClick={() => onChange({ ...model, routes: model.routes.filter((_, i) => i !== idx) })}
            aria-label="Remove route"
          >
            <Icon name="trash" size="2xs" color="subtle" />
          </Button>
        </Stack>
      </Stack>
    );
  }

  return (
    <Stack gap="relaxed">
      <Stack gap="snug">
        <Text size="supporting" weight="emphasis">
          Routing Strategy
        </Text>
        <RadioGroup
          value={model.strategy}
          onValueChange={(value) =>
            onChange({ ...model, strategy: value as VirtualModel['strategy'] })
          }
          aria-label="Routing strategy"
        >
          <Grid cols={{ base: 1, md: 3 }} gap="snug">
            {STRATEGIES.map((s) => (
              <RadioCard
                key={s.value}
                value={s.value}
                selected={model.strategy === s.value}
                onSelect={(value) =>
                  onChange({ ...model, strategy: value as VirtualModel['strategy'] })
                }
                icon={s.iconName}
                title={s.label}
                description={s.desc}
                disabled={disabled}
              />
            ))}
          </Grid>
        </RadioGroup>
      </Stack>

      <Stack gap="snug">
        <Stack direction="horizontal" align="center" justify="between" gap="snug">
          <Text size="supporting" weight="emphasis">
            Routes
          </Text>
          <Button
            variant="ghost"
            size={isDesktop ? 'sm' : 'lg'}
            disabled={disabled || providers.length === 0}
            onClick={() => {
              onChange({
                ...model,
                routes: [
                  ...model.routes,
                  {
                    id: crypto.randomUUID(),
                    provider: providers[0],
                    modelId: '',
                    priority: model.routes.length + 1,
                    weight: 0,
                    inputCostPer1M: 0,
                    outputCostPer1M: 0,
                    enabled: true,
                  },
                ],
              });
            }}
          >
            <Icon name="plus" size="2xs" />
            Add Route
          </Button>
        </Stack>

        {providers.length === 0 && (
          <Text size="caption" color="muted">
            No providers are registered. Apply an InferenceProvider resource to add routes.
          </Text>
        )}

        {model.strategy === 'weighted' && (
          <StatusLabel status={weightTotal === 100 ? 'healthy' : 'degraded'} size="caption" muted>
            {weightTotal === 100
              ? 'Weights total 100%'
              : `Weights must sum to 100%. Current total: ${weightTotal}%`}
          </StatusLabel>
        )}

        <Stack gap="snug">
          {model.routes.map((route, idx) => {
            const pm = route.modelId
              ? providerModels.find(
                  (m) => m.provider === route.provider && m.modelId === route.modelId,
                )
              : undefined;
            const pricing = pm?.pricing;
            return (
              <DragCard
                key={route.id || idx}
                draggable={!disabled}
                dragging={draggingIdx === idx}
                dropTarget={overIdx === idx && draggingIdx !== null}
                onDragStart={() => handleDragStart(idx)}
                onDragOver={(e) => handleDragOver(e, idx)}
                onDragLeave={handleDragLeave}
                onDrop={() => handleDrop(idx)}
                onDragEnd={handleDragEnd}
              >
                {/* Left column: drag handle + priority number */}
                <Stack direction="vertical" align="center" gap="tight" shrink paddingTop="snug">
                  <Icon name="grip-vertical" color="muted" cursorGrab />
                  {model.strategy === 'priority' && (
                    <StepDot variant="surface" size="sm">
                      {idx + 1}
                    </StepDot>
                  )}
                </Stack>

                {/* Center column: all fields stacked */}
                <Stack direction="vertical" grow gap="snug" minWidth="none">
                  <NativeSelect
                    disabled={disabled}
                    value={route.provider}
                    aria-label={`Provider of route ${idx + 1}`}
                    onChange={(e) =>
                      updateRoute(idx, { provider: e.target.value as Provider, modelId: '' })
                    }
                  >
                    {providerOptions(route.provider).map((p) => (
                      <option key={p} value={p}>
                        {providerTitle(p)}
                      </option>
                    ))}
                  </NativeSelect>

                  {modelsForProvider(route.provider).length > 0 ? (
                    <NativeSelect
                      disabled={disabled}
                      value={route.modelId}
                      aria-label={`Model of route ${idx + 1}`}
                      onChange={(e) => {
                        const modelId = e.target.value;
                        const chosen = providerModels.find(
                          (m) => m.provider === route.provider && m.modelId === modelId,
                        );
                        updateRoute(idx, {
                          modelId,
                          inputCostPer1M:
                            chosen?.pricing?.effective_input_cost_per_1m ?? route.inputCostPer1M,
                          outputCostPer1M:
                            chosen?.pricing?.effective_output_cost_per_1m ?? route.outputCostPer1M,
                        });
                      }}
                      mono
                    >
                      <option value="">Select a model…</option>
                      {Array.from(new Set(modelsForProvider(route.provider).map((m) => m.family)))
                        .sort()
                        .map((family) => (
                          <optgroup key={family} label={family}>
                            {modelsForProvider(route.provider)
                              .filter((m) => m.family === family)
                              .map((m) => (
                                <option key={m.modelId} value={m.modelId}>
                                  {m.displayName || m.modelId}
                                </option>
                              ))}
                          </optgroup>
                        ))}
                    </NativeSelect>
                  ) : (
                    <Input
                      mono
                      disabled={disabled}
                      value={route.modelId}
                      aria-label={`Provider model ID of route ${idx + 1}`}
                      onChange={(e) => updateRoute(idx, { modelId: e.target.value })}
                      placeholder="Provider model ID"
                    />
                  )}

                  {/* Synced pricing display */}
                  <Grid cols={2} gap="snug">
                    <Stack gap="tight">
                      <Text size="caption" color="muted">
                        Input /1M
                      </Text>
                      <Output field>
                        <Text size="caption" mono color={pricing ? 'foreground' : 'subtle'}>
                          {pricing ? fmtCost(pricing.effective_input_cost_per_1m) : '–'}
                        </Text>
                      </Output>
                    </Stack>
                    <Stack gap="tight">
                      <Text size="caption" color="muted">
                        Output /1M
                      </Text>
                      <Output field>
                        <Text size="caption" mono color={pricing ? 'foreground' : 'subtle'}>
                          {pricing ? fmtCost(pricing.effective_output_cost_per_1m) : '–'}
                        </Text>
                      </Output>
                    </Stack>
                  </Grid>

                  {/* On a narrow panel the controls sit under the fields, not in a column of their own. */}
                  {isDesktop ? null : routeControls(route, idx)}
                </Stack>

                {/* Right column: weight (weighted only), order, toggle, delete */}
                {isDesktop ? (
                  <Stack direction="vertical" align="end" gap="snug" shrink>
                    {routeControls(route, idx)}
                  </Stack>
                ) : null}
              </DragCard>
            );
          })}
        </Stack>

        {model.strategy === 'priority' && (
          <Text size="caption" color="muted">
            Route 1 is primary. On failure the gateway tries subsequent routes in order.
          </Text>
        )}
        {model.strategy === 'lowest_cost' && (
          <Text size="caption" color="muted">
            At request time the gateway selects the cheapest available route. Failover still applies
            if the selected route errors.
          </Text>
        )}
      </Stack>
    </Stack>
  );
}
