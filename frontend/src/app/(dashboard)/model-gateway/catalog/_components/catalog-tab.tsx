'use client';

import { useState, useCallback, useMemo } from 'react';
import {
  Alert,
  Badge,
  Button,
  Icon,
  Stack,
  Tabs,
  TabsContent,
  TabsList,
  TabsTrigger,
  Text,
} from '@keelgate/hades';
import { ManagedInGitCallout, PageHeader, PermissionHint, ScrollRow } from '@keelgate/components';
import { useHasScope } from '../../../_components/permissions-provider';
import type {
  VirtualModel as ApiVirtualModel,
  ProviderModel as ApiProviderModel,
  ProviderStatusWire,
} from '../../_services/catalog-server';
import type { VirtualModel, Provider } from '../_types/catalog';
import { toVirtualModel, toProviderModel, vmFullId } from '../_utils/catalog-api';
import { useCatalogProviders } from '../_hooks/use-catalog-providers';
import { NEW_VIRTUAL_MODEL, VirtualModelsSection } from './virtual-models-section';
import { ProviderCatalogSection } from './provider-catalog-section';
import { ProvidersSection } from './providers-section';
import { EditorPanel } from './editor-panel';
import { SyncStatusBanner } from './sync-status-banner';
import type { SyncSummary } from './sync-status-banner';

interface CatalogTabProps {
  initialVirtualModels: ApiVirtualModel[];
  initialProviderModels: ApiProviderModel[];
  initialProviders: ProviderStatusWire[];
  providersError?: string | null;
  initialError?: string | null;
  syncSummary: SyncSummary;
  /** False when the platform takes virtual models from the configuration repository only. */
  apiAuthoring?: boolean;
  /** The same switch as the provider list reports it: false hides adding and changing providers. */
  providerAuthoring?: boolean;
  /** The tab a link asked for. */
  initialTab?: string;
}

const TABS = ['virtual', 'provider', 'providers'];

export function CatalogTab({
  initialVirtualModels,
  initialProviderModels,
  initialProviders: loadedProviders,
  providersError,
  initialError,
  syncSummary,
  apiAuthoring = true,
  providerAuthoring = false,
  initialTab = 'virtual',
}: CatalogTabProps) {
  const canWrite = useHasScope('platform:catalog:write');
  const canAddProvider = canWrite && providerAuthoring;
  const [tab, setTab] = useState(TABS.includes(initialTab) ? initialTab : 'virtual');
  const [addingProvider, setAddingProvider] = useState(false);
  const {
    providers: initialProviders,
    providerModels: loadedProviderModels,
    refresh: refreshProviders,
    changeModel: changeProviderModel,
  } = useCatalogProviders(loadedProviders, initialProviderModels);
  const [selectedModel, setSelectedModel] = useState<VirtualModel | null>(null);
  const [virtualModels, setVirtualModels] = useState<VirtualModel[]>(
    initialVirtualModels.map(toVirtualModel),
  );
  const providerModels = useMemo(
    () => loadedProviderModels.map(toProviderModel),
    [loadedProviderModels],
  );
  // Routes may target any registered provider, including one whose discovery failed.
  const routeProviders = useMemo(
    () =>
      Array.from(
        new Set([...initialProviders.map((p) => p.name), ...providerModels.map((m) => m.provider)]),
      ).sort() as Provider[],
    [initialProviders, providerModels],
  );

  const handleModelSaved = useCallback((saved: VirtualModel) => {
    setVirtualModels((prev) => {
      const idx = prev.findIndex((m) => m.id === saved.id);
      if (idx >= 0) {
        const updated = [...prev];
        updated[idx] = saved;
        return updated;
      }
      return [...prev, saved];
    });
  }, []);

  const handleModelDeleted = useCallback((id: string) => {
    setVirtualModels((prev) => prev.filter((m) => m.id !== id));
  }, []);

  /** The models as they are now, or null when they did not load. */
  const readVirtualModels = useCallback(async () => {
    const res = await fetch('/api/catalog/virtual-models', { cache: 'no-store' }).catch(() => null);
    const body = res?.ok ? ((await res.json()) as { data?: ApiVirtualModel[] }) : null;
    return body?.data?.map(toVirtualModel) ?? null;
  }, []);

  // The gateway resolves which price applies, to provider models and to the virtual ones on them.
  const handlePriced = useCallback(async () => {
    const [models] = await Promise.all([readVirtualModels(), refreshProviders()]);
    if (models) setVirtualModels(models);
  }, [readVirtualModels, refreshProviders]);

  const openVirtualModel = useCallback(
    async (fullId: string) => {
      let found = virtualModels.find((m) => vmFullId(m) === fullId);
      if (!found) {
        // Made elsewhere since the page loaded.
        found = (await readVirtualModels())?.find((m) => vmFullId(m) === fullId);
      }
      if (!found) return;
      // The add dialog must not come back with the Providers tab.
      setAddingProvider(false);
      setTab('virtual');
      setSelectedModel(found);
    },
    [virtualModels, readVirtualModels],
  );

  const priced = providerModels.filter((m) => m.pricing !== undefined).length;
  const tabs = [
    { value: 'virtual', label: 'Virtual models', count: virtualModels.length },
    { value: 'provider', label: 'Provider models', count: providerModels.length },
    { value: 'providers', label: 'Providers', count: initialProviders.length },
  ];

  return (
    <Stack gap="comfortable">
      <PageHeader
        title="Model catalog"
        status={
          <Badge variant="outline" size="sm">
            Platform admin
          </Badge>
        }
        description="Virtual models, their routes and the provider models behind them. Changes apply at once, with no gateway restart."
        {...(tab === 'virtual' &&
          apiAuthoring && {
            primaryAction: (
              <PermissionHint allowed={canWrite} action="change the model catalog">
                <Button disabled={!canWrite} onClick={() => setSelectedModel(NEW_VIRTUAL_MODEL)}>
                  <Icon name="plus" size="2xs" />
                  New virtual model
                </Button>
              </PermissionHint>
            ),
          })}
        {...(tab === 'providers' &&
          canAddProvider &&
          initialProviders.length > 0 && {
            primaryAction: (
              <Button onClick={() => setAddingProvider(true)}>
                <Icon name="plus" size="2xs" />
                Add provider
              </Button>
            ),
          })}
      />

      {initialError && (
        <Alert variant="error">
          <Icon name="alert-circle" size="2xs" color="status-error" />
          <Text size="supporting">The catalog did not load: {initialError}</Text>
        </Alert>
      )}
      <SyncStatusBanner sync={syncSummary} priced={priced} total={providerModels.length} />
      {!apiAuthoring && <ManagedInGitCallout subject="Virtual models" />}

      <Tabs value={tab} onValueChange={setTab}>
        <ScrollRow>
          <TabsList>
            {tabs.map((t) => (
              <TabsTrigger key={t.value} value={t.value}>
                {t.label}{' '}
                <Text as="span" size="caption" color="subtle" tabular>
                  {t.count}
                </Text>
              </TabsTrigger>
            ))}
          </TabsList>
        </ScrollRow>
        <Stack paddingTop="comfortable">
          <TabsContent value="virtual">
            <VirtualModelsSection models={virtualModels} onSelect={setSelectedModel} />
          </TabsContent>
          <TabsContent value="provider">
            <ProviderCatalogSection
              models={providerModels}
              onChange={changeProviderModel}
              onPriced={() => void handlePriced()}
            />
          </TabsContent>
          <TabsContent value="providers">
            <ProvidersSection
              providers={initialProviders}
              error={providersError}
              apiAuthoring={providerAuthoring}
              adding={addingProvider}
              onAddingChange={setAddingProvider}
              onChanged={refreshProviders}
              onModelCreated={(model) => handleModelSaved(toVirtualModel(model))}
              onOpenVirtualModel={(id) => void openVirtualModel(id)}
            />
          </TabsContent>
        </Stack>
      </Tabs>

      {selectedModel && (
        <EditorPanel
          model={selectedModel}
          onClose={() => setSelectedModel(null)}
          onSaved={handleModelSaved}
          onDeleted={handleModelDeleted}
          providerModels={providerModels}
          providers={routeProviders}
          apiAuthoring={apiAuthoring}
        />
      )}
    </Stack>
  );
}
