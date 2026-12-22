'use client';

import { useState, useCallback, useMemo } from 'react';
import {
  Alert,
  Badge,
  Button,
  Grid,
  Icon,
  Stack,
  Tabs,
  TabsContent,
  TabsList,
  TabsTrigger,
  Text,
} from '@keelgate/hades';
import { ManagedInGitCallout, useIsDesktop } from '@keelgate/components';
import type {
  VirtualModel as ApiVirtualModel,
  ProviderModel as ApiProviderModel,
  ProviderStatusWire,
} from '../../_services/catalog-server';
import { GatewayPageHeader } from '../../_components/gateway-page-header';
import { GatewayStatTile } from '../../_components/gateway-stat-tile';
import type { VirtualModel, Provider } from '../_types/catalog';
import { toVirtualModel, toProviderModel, vmFullId } from '../_utils/catalog-api';
import { useCatalogProviders } from '../_hooks/use-catalog-providers';
import { useHasScope } from '../../../_components/permissions-provider';
import { VirtualModelsSection } from './virtual-models-section';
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
}

export function CatalogTab({
  initialVirtualModels,
  initialProviderModels,
  initialProviders: loadedProviders,
  providersError,
  initialError,
  syncSummary,
  apiAuthoring = true,
  providerAuthoring = false,
}: CatalogTabProps) {
  const isDesktop = useIsDesktop();
  const canAddProvider = useHasScope('platform:catalog:write') && providerAuthoring;
  const [tab, setTab] = useState('virtual');
  const [addingProvider, setAddingProvider] = useState(false);
  const {
    providers: initialProviders,
    providerModels: loadedProviderModels,
    refresh: refreshProviders,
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

  const openVirtualModel = useCallback(
    async (fullId: string) => {
      let found = virtualModels.find((m) => vmFullId(m) === fullId);
      if (!found) {
        // Made elsewhere since the page loaded.
        const res = await fetch('/api/catalog/virtual-models', { cache: 'no-store' });
        const body = res.ok ? ((await res.json()) as { data?: ApiVirtualModel[] }) : null;
        found = body?.data?.map(toVirtualModel).find((m) => vmFullId(m) === fullId);
      }
      if (!found) return;
      // The add dialog must not come back with the Providers tab.
      setAddingProvider(false);
      setTab('virtual');
      setSelectedModel(found);
    },
    [virtualModels],
  );

  const enabledVMs = virtualModels.filter((m) => m.enabled).length;
  const enabledPMs = providerModels.filter((m) => m.enabled).length;
  const readyProviders = initialProviders.filter((p) => p.status === 'ready').length;
  const providerHint = providersError
    ? 'unavailable'
    : initialProviders.length > 0
      ? `${readyProviders} ready`
      : 'none registered';

  return (
    <Stack gap="comfortable">
      <GatewayPageHeader
        title="Model catalog"
        description="Virtual models, their routes and the provider models behind them. Changes apply at once, with no gateway restart."
        badge={
          <Badge variant="outline" size="sm">
            Platform admin
          </Badge>
        }
        actions={
          tab === 'providers' && canAddProvider && initialProviders.length > 0 ? (
            <Button size={isDesktop ? 'sm' : 'lg'} onClick={() => setAddingProvider(true)}>
              <Icon name="plus" size="2xs" />
              Add provider
            </Button>
          ) : undefined
        }
      />

      {initialError && (
        <Alert variant="error">
          <Icon name="alert-circle" size="2xs" color="status-error" />
          <Text size="caption" color="muted">
            Failed to load catalog: {initialError}
          </Text>
        </Alert>
      )}
      <SyncStatusBanner sync={syncSummary} />
      {!apiAuthoring && <ManagedInGitCallout subject="Virtual models" />}

      <Grid cols={{ base: 2, lg: 4 }} gap="snug">
        <GatewayStatTile icon="layers" label="Virtual models" value={String(virtualModels.length)}>
          <Text size="caption" color="subtle">
            {enabledVMs} enabled · {virtualModels.length - enabledVMs} disabled
          </Text>
        </GatewayStatTile>
        <GatewayStatTile
          icon="circle-dot"
          label="Provider models"
          value={String(providerModels.length)}
        >
          <Text size="caption" color="subtle">
            {enabledPMs} enabled · {providerModels.length - enabledPMs} disabled
          </Text>
        </GatewayStatTile>
        <GatewayStatTile
          icon="network"
          label="Providers"
          value={initialProviders.length > 0 ? String(initialProviders.length) : '—'}
        >
          <Text size="caption" color="subtle">
            {providerHint}
          </Text>
        </GatewayStatTile>
        <GatewayStatTile
          icon="shield-check"
          label="Policy scopes"
          value={String(virtualModels.length)}
        >
          <Text size="caption" color="subtle">
            auto-registered
          </Text>
        </GatewayStatTile>
      </Grid>

      <Tabs value={tab} onValueChange={setTab}>
        <Stack overflow="auto">
          <TabsList>
            <TabsTrigger value="virtual">
              {isDesktop ? 'Virtual Models' : 'Virtual'}
              {isDesktop ? (
                <Badge variant="secondary" size="sm">
                  {virtualModels.length}
                </Badge>
              ) : null}
            </TabsTrigger>
            <TabsTrigger value="provider">
              {isDesktop ? 'Provider Catalog' : 'Catalog'}
              {isDesktop ? (
                <Badge variant="secondary" size="sm">
                  {providerModels.length}
                </Badge>
              ) : null}
            </TabsTrigger>
            <TabsTrigger value="providers">
              Providers
              {isDesktop ? (
                <Badge variant="secondary" size="sm">
                  {initialProviders.length}
                </Badge>
              ) : null}
            </TabsTrigger>
          </TabsList>
        </Stack>
        <Stack paddingTop="comfortable">
          <TabsContent value="virtual">
            <VirtualModelsSection
              models={virtualModels}
              onSelect={setSelectedModel}
              apiAuthoring={apiAuthoring}
            />
          </TabsContent>
          <TabsContent value="provider">
            <ProviderCatalogSection models={providerModels} />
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
