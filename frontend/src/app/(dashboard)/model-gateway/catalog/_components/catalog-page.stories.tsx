import type { Meta, StoryObj } from '@storybook/react';
import { expect, userEvent, waitFor, within } from 'storybook/test';
import { dashboardPage, sessionRoutes, ALL_NAV_SCOPES } from '@keelgate/storybook/dashboard-frame';
import CatalogLayout from '../layout';
import type { ProviderStatusWire } from '../../_services/catalog-server';
import { CatalogTab } from './catalog-tab';
import {
  PRICING_ENTRIES,
  PROVIDER_MODELS,
  VIRTUAL_MODELS,
} from '../../_components/model-mock-data';

/** Each provider model with its price, as the gateway lists them. */
const PRICED_MODELS = PROVIDER_MODELS.map((model) => {
  const pricing = PRICING_ENTRIES.find(
    (p) => p.provider === model.provider && p.model_id === model.model_id,
  );
  return pricing === undefined ? model : { ...model, pricing };
});

/** Every route target under its provider instance, so that the editor shows each route's price. */
const ROUTE_MODELS = VIRTUAL_MODELS.flatMap((vm) => vm.routes).flatMap((route) => {
  const model = PRICED_MODELS.find((m) => m.model_id === route.model_id);
  return model === undefined ? [] : [{ ...model, provider: route.provider }];
});

/** Two registered providers, one healthy and one failing discovery. */
const PROVIDERS: ProviderStatusWire[] = [
  {
    name: 'bedrock:prod',
    type: 'bedrock',
    display_name: 'AWS Bedrock (prod)',
    resource: 'prod',
    location: 'us-east-1',
    credential_mode: 'workload identity',
    status: 'ready',
    model_count: 12,
    last_discovered_at: '2026-10-01T02:00:00Z',
  },
  {
    name: 'ollama',
    type: 'compatible',
    display_name: 'Ollama (host)',
    resource: 'ollama',
    location: 'http://host.docker.internal:11434/v1',
    credential_mode: 'none',
    status: 'ready',
    model_count: 7,
    last_discovered_at: '2026-10-01T02:05:00Z',
  },
  {
    name: 'compatible:openrouter',
    type: 'compatible',
    display_name: 'OpenRouter',
    resource: 'openrouter',
    location: 'https://openrouter.ai/api/v1',
    credential_mode: 'secret',
    status: 'error',
    error: 'discovery failed: upstream returned 401',
    model_count: 0,
  },
];

/** The platform admin catalog: virtual models, routing, and provider pricing. */
const meta: Meta<typeof CatalogTab> = {
  title: 'Pages/Models/Catalog',
  component: CatalogTab,
  parameters: {
    layout: 'fullscreen',
    nextjs: { appDirectory: true, navigation: { pathname: '/model-gateway/catalog' } },
  },
  decorators: [
    dashboardPage(
      {
        // The catalog layout guards on this scope, which the default session lacks.
        ...sessionRoutes([...ALL_NAV_SCOPES, 'platform:catalog:write']),
        'GET /api/catalog/pricing': { data: PRICING_ENTRIES },
        'GET /api/catalog/virtual-models': { data: VIRTUAL_MODELS },
        'GET /api/catalog/provider-models': { data: PROVIDER_MODELS },
      },
      CatalogLayout,
    ),
  ],
};

export default meta;
type Story = StoryObj<typeof CatalogTab>;

export const Default: Story = {
  args: {
    initialProviders: PROVIDERS,
    initialVirtualModels: VIRTUAL_MODELS,
    initialProviderModels: PRICED_MODELS,
    initialError: null,
    syncSummary: {
      lastSyncedAt: '2026-10-01T02:00:00Z',
      modelsWithPricing: PRICING_ENTRIES.length,
      pricingFetchFailed: false,
      isStale: false,
    },
  },
};

/** The Providers tab: registered providers with their status, endpoint, credentials and model count. */
export const ProvidersTab: Story = {
  ...Default,
  play: async ({ canvasElement }) => {
    await userEvent.click(await within(canvasElement).findByRole('tab', { name: /Providers/ }));
  },
};

export const Empty: Story = {
  args: {
    initialProviders: [],
    initialVirtualModels: [],
    initialProviderModels: [],
    initialError: null,
    syncSummary: {
      lastSyncedAt: null,
      modelsWithPricing: 0,
      pricingFetchFailed: false,
      isStale: false,
    },
  },
};

export const LoadError: Story = {
  args: {
    initialProviders: [],
    initialVirtualModels: [],
    initialProviderModels: [],
    initialError: 'Failed to reach inference gateway',
    syncSummary: {
      lastSyncedAt: null,
      modelsWithPricing: 0,
      pricingFetchFailed: true,
      isStale: false,
    },
  },
};

/** The Provider models tab: every discovered provider model with its price. */
export const ProviderCatalogTab: Story = {
  ...Default,
  play: async ({ canvasElement }) => {
    await userEvent.click(
      await within(canvasElement).findByRole('tab', { name: /Provider models/ }),
    );
  },
};

/** Opens the first row under `name`: a table row on a wide screen, a card on a narrow one. */
async function openFirst(canvasElement: HTMLElement, name: RegExp) {
  const role = window.matchMedia('(min-width: 1100px)').matches ? 'row' : 'button';
  const [first] = await within(canvasElement).findAllByRole(role, { name });
  if (first !== undefined) await userEvent.click(first);
}

/** Opens the editor for the first virtual model: identity, strategy and routes. */
export const EditorOpen: Story = {
  args: { ...Default.args, initialProviderModels: [...PRICED_MODELS, ...ROUTE_MODELS] },
  play: async ({ canvasElement }) => openFirst(canvasElement, /^Open virtual model/),
};

/** Opens the pricing dialog for the first provider model: synced price, overrides and the switch. */
export const PricingDialog: Story = {
  ...Default,
  play: async ({ canvasElement }) => {
    await userEvent.click(
      await within(canvasElement).findByRole('tab', { name: /Provider models/ }),
    );
    await openFirst(canvasElement, /^View pricing for/);
  },
};

/** Long identifiers and a stale pricing sync: names truncate, nothing pushes the page sideways. */
export const LongIdentifiers: Story = {
  args: {
    ...Default.args,
    initialVirtualModels: VIRTUAL_MODELS.map((m, i) =>
      i === 0
        ? {
            ...m,
            name: 'claude-sonnet-4-6-extended-thinking-with-a-very-long-identifier-suffix',
            display_name: 'Claude Sonnet 4.6 (extended thinking, long-context, eu-west-1 only)',
          }
        : m,
    ),
    syncSummary: {
      lastSyncedAt: '2026-09-20T02:00:00Z',
      modelsWithPricing: 1,
      pricingFetchFailed: false,
      isStale: true,
    },
  },
};

/** Virtual models come from the configuration repository only: no action to add one. */
export const ReadOnly: Story = { args: { ...Default.args, apiAuthoring: false } };

/** The daily price sync has not run for days. */
export const SyncFailed: Story = {
  args: {
    ...Default.args,
    syncSummary: {
      lastSyncedAt: '2026-09-20T02:00:00Z',
      modelsWithPricing: 19,
      pricingFetchFailed: false,
      isStale: true,
    },
  },
};

/** The editor for a model that does not exist yet. */
export const NewVirtualModel: Story = {
  ...Default,
  play: async ({ canvasElement }) => {
    // The page draws again once the person's scopes have loaded, which closes a panel opened
    // before that, so the press is repeated until the panel is there.
    await waitFor(
      async () => {
        await userEvent.click(
          within(canvasElement).getByRole('button', { name: 'New virtual model' }),
        );
        await expect(
          within(canvasElement.ownerDocument.body).getByRole('heading', {
            name: 'New virtual model',
          }),
        ).toBeVisible();
      },
      { timeout: 10_000, interval: 500 },
    );
  },
};
