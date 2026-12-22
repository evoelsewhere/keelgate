import type { Meta, StoryObj } from '@storybook/react';
import { userEvent, within } from 'storybook/test';
import { dashboardPage, sessionRoutes, ALL_NAV_SCOPES } from '@keelgate/storybook/dashboard-frame';
import CatalogLayout from '../layout';
import type { ProviderStatusWire } from '../../_services/catalog-server';
import { CatalogTab } from './catalog-tab';
import {
  PRICING_ENTRIES,
  PROVIDER_MODELS,
  VIRTUAL_MODELS,
} from '../../_components/model-mock-data';

/** Two registered providers, one healthy and one failing discovery. */
const PROVIDERS: ProviderStatusWire[] = [
  {
    name: 'bedrock:prod',
    type: 'bedrock',
    display_name: 'AWS Bedrock (prod)',
    resource: 'prod',
    location: 'us-east-1',
    credential_mode: 'assume-role',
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
    initialProviderModels: PROVIDER_MODELS,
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

/** The Provider Catalog tab: every discovered provider model with its effective price. */
export const ProviderCatalogTab: Story = {
  ...Default,
  play: async ({ canvasElement }) => {
    await userEvent.click(await within(canvasElement).findByRole('tab', { name: /Catalog/ }));
  },
};

/** Opens the editor for the first virtual model: identity, strategy and routes. */
export const EditorOpen: Story = {
  ...Default,
  play: async ({ canvasElement }) => {
    const [first] = await within(canvasElement).findAllByRole('button', {
      name: /^Open virtual model/,
    });
    if (first !== undefined) await userEvent.click(first);
  },
};

/** Opens the pricing dialog for the first provider model: synced price, overrides and the switch. */
export const PricingDialog: Story = {
  ...Default,
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(await canvas.findByRole('tab', { name: /Catalog/ }));
    const [first] = await canvas.findAllByRole('button', { name: /^View pricing for/ });
    if (first !== undefined) await userEvent.click(first);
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
