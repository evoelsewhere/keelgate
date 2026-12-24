'use client';

/** @tier 3 — model-gateway-scoped. Promote to src/components/ if a second feature needs this. */
import { useCallback, useEffect, useRef, useState } from 'react';
import {
  Alert,
  Button,
  Checkbox,
  FormField,
  Input,
  List,
  ListItem,
  ModalBody,
  ModalFooter,
  Stack,
  StatusDot,
  Text,
  Textarea,
} from '@keelgate/hades';
import { Branded, useIsDesktop } from '@keelgate/components';
import type {
  ProviderModel as ApiProviderModel,
  ProviderStatusWire,
  VirtualModel as ApiVirtualModel,
} from '../../../_services/catalog-server';
import { toVirtualModel, vmFullId, vmToApiPayload } from '../../_utils/catalog-api';
import type { Provider } from '../../_types/catalog';
import {
  clisFor,
  DECISION_MODEL_SENTENCE,
  familyFor,
  isConsoleProvider,
  parseModelIds,
  virtualNameFor,
} from '../../_utils/providers';
import {
  createVirtualModel,
  listProviderModels,
  listProviders,
  updateProvider,
} from '../../_utils/providers-api';

export const DISCOVERY_POLL_MS = 2000;
export const DISCOVERY_TIMEOUT_MS = 30_000;

export interface OfferModelsActions {
  onModelCreated: (model: ApiVirtualModel) => void;
  /** Opens a virtual model by its `family/name`. */
  onOpenVirtualModel: (fullId: string) => void;
}

interface OfferModelsStepProps extends OfferModelsActions {
  provider: ProviderStatusWire;
  onClose: () => void;
}

type Discovery =
  | { phase: 'waiting' }
  | { phase: 'list'; models: ApiProviderModel[]; warning: string | null }
  | { phase: 'manual'; reason: string };

interface Offer {
  model: ApiProviderModel;
  fullId: string;
  state: 'saving' | 'created' | 'exists' | 'failed';
  message?: string;
}

const isDecision = (m: ApiProviderModel) => m.capabilities?.includes('decision') ?? false;

const wait = (ms: number) => new Promise<void>((resolve) => setTimeout(resolve, ms));

/**
 * Waits until the gateway has discovered a provider, for at most 30 seconds.
 * With `expected`, it waits for those model ids to be listed.
 */
async function discover(
  name: string,
  expected: string[],
  cancelled: () => boolean,
): Promise<Discovery> {
  const deadline = Date.now() + DISCOVERY_TIMEOUT_MS;
  while (!cancelled()) {
    const list = await listProviders();
    const provider = list.ok ? list.data.data.find((p) => p.name === name) : undefined;
    if (provider?.status === 'disabled') {
      return {
        phase: 'manual',
        reason: 'This provider is disabled. Enable it to list its models.',
      };
    }
    if (provider && provider.status !== 'pending') {
      const res = await listProviderModels();
      const models = res.ok ? res.data.data.filter((m) => m.provider === name) : [];
      const complete = expected.every((id) => models.some((m) => m.model_id === id));
      if (models.length > 0 && complete) {
        return { phase: 'list', models, warning: provider.error ?? null };
      }
      if (res.ok && expected.length === 0) {
        return { phase: 'manual', reason: provider.error ?? 'The provider listed no models.' };
      }
    }
    if (Date.now() >= deadline) break;
    await wait(DISCOVERY_POLL_MS);
  }
  return { phase: 'manual', reason: 'The gateway has not listed the models after 30 seconds.' };
}

/**
 * Chooses which models of a saved provider to offer, and makes one virtual model
 * for each. A name that exists is left as it is.
 */
export function OfferModelsStep({
  provider,
  onClose,
  onModelCreated,
  onOpenVirtualModel,
}: OfferModelsStepProps) {
  const isDesktop = useIsDesktop();
  const size = isDesktop ? 'sm' : 'lg';
  const [discovery, setDiscovery] = useState<Discovery>({ phase: 'waiting' });
  const [query, setQuery] = useState('');
  const [chosen, setChosen] = useState<string[]>([]);
  const [offers, setOffers] = useState<Offer[]>([]);
  const [manual, setManual] = useState('');
  const [manualError, setManualError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const run = useRef(0);

  /** Reads the models in the background. A newer call, or leaving the step, drops the answer. */
  const look = useCallback(
    async (expected: string[]) => {
      run.current += 1;
      const id = run.current;
      const found = await discover(provider.name, expected, () => run.current !== id);
      if (run.current === id) setDiscovery(found);
    },
    [provider.name],
  );

  useEffect(() => {
    void look([]);
    return () => {
      run.current += 1;
    };
  }, [look]);

  function lookAgain(expected: string[]) {
    setDiscovery({ phase: 'waiting' });
    return look(expected);
  }

  async function submitManualIds() {
    const ids = parseModelIds(manual);
    if (ids.length === 0) {
      setManualError('Enter at least one model id.');
      return;
    }
    setBusy(true);
    setManualError(null);
    // The version and the listed models may have changed since the dialog opened.
    const list = await listProviders();
    const current = (list.ok && list.data.data.find((p) => p.name === provider.name)) || provider;
    const res = await updateProvider(current.resource, {
      version: current.version ?? 0,
      display_name: current.display_name ?? '',
      enabled: current.enabled ?? true,
      models: Array.from(new Set([...(current.models ?? []), ...ids])),
    });
    setBusy(false);
    if (!res.ok) {
      setManualError(res.message);
      return;
    }
    setChosen(ids);
    await lookAgain(ids);
  }

  async function offer(models: ApiProviderModel[]) {
    setBusy(true);
    for (const model of models) {
      const virtual = {
        id: '',
        family: familyFor(provider, model.family),
        name: virtualNameFor(model.model_id),
        displayName: model.display_name || model.model_id,
        description: '',
        strategy: 'priority' as const,
        enabled: true,
        declared: false,
        routes: [
          {
            id: '',
            provider: provider.name as Provider,
            modelId: model.model_id,
            priority: 1,
            weight: 100,
            inputCostPer1M: 0,
            outputCostPer1M: 0,
            enabled: true,
          },
        ],
      };
      const fullId = vmFullId(virtual);
      const set = (next: Offer) =>
        setOffers((prev) =>
          prev.some((o) => o.model.model_id === model.model_id)
            ? prev.map((o) => (o.model.model_id === model.model_id ? next : o))
            : [...prev, next],
        );
      set({ model, fullId, state: 'saving' });
      const res = await createVirtualModel(vmToApiPayload(virtual));
      if (res.ok) {
        onModelCreated(res.data.data);
        set({ model, fullId: vmFullId(toVirtualModel(res.data.data)), state: 'created' });
      } else if (res.code === 'resource_already_exists') {
        set({ model, fullId, state: 'exists' });
      } else {
        // A provider model can be behind one virtual model only.
        const message =
          res.code === 'conflict'
            ? 'This model is already offered under another name.'
            : res.message;
        set({ model, fullId, state: 'failed', message });
      }
    }
    setBusy(false);
  }

  if (offers.length > 0) {
    const failed = offers.filter((o) => o.state === 'failed');
    return (
      <>
        <ModalBody flushY>
          <List separator aria-label="Result for each model">
            {offers.map((o) => (
              <ListItem key={o.model.model_id}>
                <OfferResult offer={o} onOpen={onOpenVirtualModel} />
              </ListItem>
            ))}
          </List>
        </ModalBody>
        <ModalFooter>
          {failed.length > 0 && (
            <Button
              variant="outline"
              size={size}
              disabled={busy}
              onClick={() => void offer(failed.map((o) => o.model))}
            >
              Try failed again
            </Button>
          )}
          <Button size={size} disabled={busy} onClick={onClose}>
            Done
          </Button>
        </ModalFooter>
      </>
    );
  }

  const models = discovery.phase === 'list' ? discovery.models : [];
  const q = query.trim().toLowerCase();
  const matches = models.filter(
    (m) => m.model_id.toLowerCase().includes(q) || m.display_name.toLowerCase().includes(q),
  );
  const selected = models.filter((m) => chosen.includes(m.model_id));
  const unpriced = models.some((m) => !m.pricing);
  const hasDecision = models.some(isDecision);
  const noun = selected.length > 0 && selected.every(isDecision) ? 'decision model' : 'model';

  return (
    <>
      <ModalBody flushY>
        {discovery.phase === 'waiting' && (
          <Text size="supporting" color="muted" role="status">
            The gateway is reading the models of this provider…
          </Text>
        )}

        {discovery.phase === 'manual' && (
          <Stack gap="comfortable">
            <Alert variant="warning">
              <Text size="supporting">{discovery.reason}</Text>
            </Alert>
            <Stack direction="horizontal">
              <Button
                variant="outline"
                size={size}
                disabled={busy}
                onClick={() => void lookAgain([])}
              >
                Check again
              </Button>
            </Stack>
            {isConsoleProvider(provider) && (
              <Stack gap="snug" align="start">
                <Stack maxWidth="full" data-slot="manual-ids">
                  <FormField
                    label="Model ids, one per line"
                    hint="The provider will offer only the ids listed for it."
                    {...(manualError && { error: manualError })}
                  >
                    <Textarea
                      mono
                      rows={4}
                      value={manual}
                      onChange={(e) => setManual(e.target.value)}
                    />
                  </FormField>
                </Stack>
                <Button size={size} disabled={busy} onClick={() => void submitManualIds()}>
                  Use these ids
                </Button>
              </Stack>
            )}
          </Stack>
        )}

        {discovery.phase === 'list' && (
          <Stack gap="snug">
            {discovery.warning && (
              <Alert variant="warning">
                <Text size="supporting">{discovery.warning}</Text>
              </Alert>
            )}
            <Text size="supporting" color="muted">
              Each model you choose gets its own name in the catalog and can be called at once.
              {unpriced && ' The use of a model with no price does not count against budgets.'}
            </Text>
            {hasDecision && (
              <Text size="supporting" color="muted">
                {DECISION_MODEL_SENTENCE}
              </Text>
            )}
            <Input
              type="search"
              aria-label="Search models"
              placeholder="Search models…"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
            />
            {matches.length === 0 ? (
              <Text size="supporting" color="muted">
                No models match your search.
              </Text>
            ) : (
              <List separator aria-label="Models">
                {matches.map((m) => {
                  const clis = clisFor(m.dialects ?? []);
                  return (
                    <ListItem key={m.model_id}>
                      <Checkbox
                        aria-label={m.display_name || m.model_id}
                        checked={chosen.includes(m.model_id)}
                        onChange={(on) =>
                          setChosen((prev) =>
                            on ? [...prev, m.model_id] : prev.filter((id) => id !== m.model_id),
                          )
                        }
                        paddingBlock="snug"
                        gap="cozy"
                      >
                        <Stack gap="tight" minWidth="none">
                          <Text size="supporting" weight="emphasis">
                            {m.display_name || m.model_id}
                          </Text>
                          <Text size="caption" color="subtle" mono>
                            {m.model_id}
                          </Text>
                          <Stack direction="horizontal" align="center" gap="snug" wrap>
                            <Text as="span" size="caption" color="muted">
                              {isDecision(m)
                                ? 'Decision model'
                                : clis.length > 0
                                  ? 'Works with'
                                  : 'Works with no coding CLI'}
                            </Text>
                            {clis.map((cli) => (
                              <Branded key={cli} name={cli.replace(' ', '-')}>
                                <Text as="span" size="caption" color="muted">
                                  {cli}
                                </Text>
                              </Branded>
                            ))}
                            {!m.pricing && (
                              <Text as="span" size="caption" color="muted">
                                No price
                              </Text>
                            )}
                          </Stack>
                        </Stack>
                      </Checkbox>
                    </ListItem>
                  );
                })}
              </List>
            )}
          </Stack>
        )}
      </ModalBody>
      <ModalFooter>
        <Button variant="ghost" size={size} onClick={onClose} disabled={busy}>
          {discovery.phase === 'list' ? 'Skip' : 'Close'}
        </Button>
        {discovery.phase === 'list' && (
          <Button
            size={size}
            disabled={busy || selected.length === 0}
            onClick={() => void offer(selected)}
          >
            {selected.length === 0
              ? hasDecision && models.every(isDecision)
                ? 'Offer a decision model'
                : 'Offer models'
              : `Offer ${selected.length} ${selected.length === 1 ? noun : `${noun}s`}`}
          </Button>
        )}
      </ModalFooter>
    </>
  );
}

function OfferResult({ offer, onOpen }: { offer: Offer; onOpen: (fullId: string) => void }) {
  const { state, fullId, model } = offer;
  const text = {
    saving: `Adding ${fullId}…`,
    created: `Offered as ${fullId}`,
    exists: `${fullId} already exists. It was left as it is.`,
    failed: `Not added. ${offer.message ?? ''}`,
  }[state];
  const dot = {
    saving: 'pending',
    created: 'healthy',
    exists: 'muted',
    failed: 'error',
  }[state] as 'pending' | 'healthy' | 'muted' | 'error';

  return (
    <Stack
      direction="horizontal"
      align="center"
      justify="between"
      gap="snug"
      paddingBlock="snug"
      wrap
    >
      <Stack gap="tight" minWidth="none">
        <Text size="supporting" weight="emphasis">
          {model.display_name || model.model_id}
        </Text>
        <Stack direction="horizontal" align="baseline" gap="snug">
          <StatusDot status={dot} size="sm" aria-hidden />
          <Text size="caption" color="muted">
            {text}
          </Text>
        </Stack>
      </Stack>
      {state === 'exists' && (
        <Button variant="outline" size="sm" onClick={() => onOpen(fullId)}>
          Open {fullId}
        </Button>
      )}
    </Stack>
  );
}
