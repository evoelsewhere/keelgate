import type { Meta, StoryObj } from '@storybook/react';
import { fireEvent, userEvent, within } from 'storybook/test';
import { dashboardPage, sessionRoutes, ALL_NAV_SCOPES } from '@keelgate/storybook/dashboard-frame';
import type { MockRoutes } from '@keelgate/storybook/mock-api';
import CatalogLayout from '../../layout';
import type { ProviderModel, ProviderStatusWire } from '../../../_services/catalog-server';
import { CatalogTab } from '../catalog-tab';

const WRITE = [...ALL_NAV_SCOPES, 'platform:catalog:write'];
const READ = [...ALL_NAV_SCOPES.filter((s) => s !== 'platform:write'), 'platform:catalog:read'];

const ANTHROPIC: ProviderStatusWire = {
  name: 'compatible:anthropic',
  resource: 'anthropic',
  type: 'compatible',
  display_name: 'Anthropic',
  location: 'https://api.anthropic.com/v1',
  credential_mode: 'secret',
  status: 'ready',
  model_count: 3,
  source: 'api',
  preset: 'anthropic',
  enabled: true,
  credential_updated_at: '2026-12-20T10:00:00Z',
  version: 2,
  last_discovered_at: '2026-12-23T08:00:00Z',
};

const PROVIDERS: ProviderStatusWire[] = [
  ANTHROPIC,
  {
    ...ANTHROPIC,
    name: 'compatible:openrouter',
    resource: 'openrouter',
    display_name: 'OpenRouter',
    location: 'https://openrouter.ai/api/v1',
    preset: 'compatible',
    apis: ['chatCompletions', 'responses', 'messages'],
    status: 'error',
    error: 'The key was refused.',
    model_count: 0,
  },
  {
    ...ANTHROPIC,
    name: 'compatible:openai',
    resource: 'openai',
    display_name: 'OpenAI',
    location: 'https://api.openai.com/v1',
    preset: 'openai',
    status: 'disabled',
    enabled: false,
    model_count: 0,
  },
  {
    ...ANTHROPIC,
    name: 'compatible:lab',
    resource: 'lab',
    display_name: 'Model server in the lab with a rather long display name',
    location: 'https://models.lab.example.internal.example.com/openai/v1',
    preset: 'compatible',
    apis: ['chatCompletions'],
    status: 'pending',
    model_count: 0,
    credential_updated_at: '',
  },
  {
    name: 'bedrock:prod',
    resource: 'prod',
    type: 'bedrock',
    display_name: 'AWS Bedrock (prod)',
    location: 'us-east-1',
    credential_mode: 'workload identity',
    status: 'ready',
    model_count: 12,
    source: 'declared',
  },
];

function model(
  id: string,
  name: string,
  dialects: string[],
  priced: boolean,
  harnesses = ['claude-code'],
): ProviderModel {
  return {
    provider: ANTHROPIC.name,
    model_id: id,
    display_name: name,
    family: 'anthropic',
    capabilities: ['chat'],
    aliases: [],
    input_modalities: ['text'],
    output_modalities: ['text'],
    dialects,
    harnesses,
    enabled: true,
    ...(priced && { pricing: {} as NonNullable<ProviderModel['pricing']> }),
  };
}

const ALL_DIALECTS = ['anthropic', 'openai', 'responses'];
const MODELS = [
  model('claude-opus-4-6', 'Claude Opus 4.6', ALL_DIALECTS, true),
  model('claude-sonnet-4-6', 'Claude Sonnet 4.6', ALL_DIALECTS, true),
  model(
    'claude-preview-with-a-very-long-model-id-2026-12-01',
    'Claude preview',
    ALL_DIALECTS,
    false,
  ),
];
/** What Xiaomi lists: models that chat, for Evo Harness, and one that speaks. */
const LISTED_MODELS = [
  model('mimo-v2.6-pro', 'mimo-v2.6-pro', ['openai', 'responses'], true, ['evo']),
  model('mimo-v2.6-flash', 'mimo-v2.6-flash', ['openai', 'responses'], true, ['evo']),
  model('mimo-v2.5-tts', 'mimo-v2.5-tts', ['openai', 'responses'], false, []),
];

const BASE_ROUTES: MockRoutes = {
  'GET /api/catalog/providers': { data: PROVIDERS, api_authoring: true },
  'GET /api/catalog/provider-models': { data: MODELS },
  'GET /api/catalog/virtual-models': { data: [] },
};

function page(routes: MockRoutes = {}, scopes: string[] = WRITE) {
  return [dashboardPage({ ...sessionRoutes(scopes), ...BASE_ROUTES, ...routes }, CatalogLayout)];
}

/** Console providers on the catalog page: their list, dialogs and states. */
const meta: Meta<typeof CatalogTab> = {
  title: 'Pages/Models/Providers',
  component: CatalogTab,
  parameters: {
    layout: 'fullscreen',
    nextjs: { appDirectory: true, navigation: { pathname: '/model-gateway/catalog' } },
  },
  args: {
    initialProviders: PROVIDERS,
    initialVirtualModels: [],
    initialProviderModels: MODELS,
    initialError: null,
    providerAuthoring: true,
    syncSummary: {
      lastSyncedAt: '2026-12-23T02:00:00Z',
      modelsWithPricing: 2,
      pricingFetchFailed: false,
      isStale: false,
    },
  },
};

export default meta;
type Story = StoryObj<typeof CatalogTab>;
type Play = NonNullable<Story['play']>;

/** Dialogs are portals, so they are looked for in the whole document. */
const screenOf = (canvasElement: HTMLElement) => within(canvasElement.ownerDocument.body);

const openTab: Play = async ({ canvasElement }) => {
  await userEvent.click(await screenOf(canvasElement).findByRole('tab', { name: /Providers/ }));
};

async function click(canvasElement: HTMLElement, name: string | RegExp) {
  await userEvent.click(await screenOf(canvasElement).findByRole('button', { name }));
}

async function openAdd(context: Parameters<Play>[0]) {
  await openTab(context);
  await click(context.canvasElement, /Add provider/);
}

async function fillKey(canvasElement: HTMLElement) {
  // Within the dialog: the sidebar's "API Keys" entry is a label too.
  const dialog = await screenOf(canvasElement).findByRole('dialog');
  // A change event: typed keys do not reach React's state on a field that opens in a dialog.
  fireEvent.change(within(dialog).getByLabelText('API key'), {
    target: { value: 'sk-story-not-a-key' },
  });
}

async function openProvider(context: Parameters<Play>[0], title: RegExp) {
  await openTab(context);
  await userEvent.click(await screenOf(context.canvasElement).findByLabelText(title));
}

export const List: Story = { decorators: page(), play: openTab };

export const Empty: Story = {
  args: { initialProviders: [] },
  decorators: page({ 'GET /api/catalog/providers': { data: [], api_authoring: true } }),
  play: openTab,
};

export const LoadError: Story = {
  args: { initialProviders: [], providersError: 'Failed to reach inference gateway' },
  decorators: page(),
  play: openTab,
};

export const WithoutWriteScope: Story = { decorators: page({}, READ), play: openTab };

export const ManagedInFilesOnly: Story = {
  args: { providerAuthoring: false, apiAuthoring: false },
  decorators: page(),
  play: openTab,
};

export const AddConnection: Story = { decorators: page(), play: openAdd };

/** OpenAI has a card of its own, and asks for its key only. */
export const AddOpenAI: Story = {
  decorators: page(),
  play: async (context) => {
    await openAdd(context);
    await userEvent.click(
      await screenOf(context.canvasElement).findByRole('radio', { name: 'OpenAI' }),
    );
  },
};

async function openList(context: Parameters<Play>[0]) {
  await openAdd(context);
  const body = screenOf(context.canvasElement);
  await userEvent.click(await body.findByRole('radio', { name: 'Evo Harness' }));
  return body.findByRole('combobox', { name: 'Search providers' });
}

async function choose(context: Parameters<Play>[0], name: RegExp) {
  await openList(context);
  await userEvent.click(
    await screenOf(context.canvasElement).findByRole('option', { name }, { timeout: 5000 }),
  );
}

/** Evo Harness opens the list, the recommended providers first. */
export const EvoList: Story = {
  decorators: page(),
  play: async (context) => {
    await openList(context);
  },
};

export const EvoSearch: Story = {
  decorators: page(),
  play: async (context) => {
    fireEvent.change(await openList(context), { target: { value: 'mini' } });
  },
};

/** An endpoint of your own stays when nothing matches. */
export const EvoSearchFindsNone: Story = {
  decorators: page(),
  play: async (context) => {
    fireEvent.change(await openList(context), { target: { value: 'no such provider' } });
  },
};

/** A listed provider asks for its key only. */
export const EvoProvider: Story = {
  decorators: page(),
  play: (context) => choose(context, /^DeepSeek/),
};

export const EvoBedrock: Story = {
  decorators: page(),
  play: (context) => choose(context, /^Amazon Bedrock/),
};

/** The form says what an API key does not reach. */
export const EvoVertexAI: Story = {
  decorators: page(),
  play: (context) => choose(context, /^Google Vertex AI/),
};

export const EvoFoundryWithProblems: Story = {
  decorators: page(),
  play: async (context) => {
    await choose(context, /^Microsoft Foundry/);
    await click(context.canvasElement, 'Save provider');
  },
};

export const EvoNameTaken: Story = {
  decorators: page({
    'POST /api/catalog/providers': () =>
      new Response(JSON.stringify({ code: 'resource_exists' }), { status: 409 }),
  }),
  play: async (context) => {
    await choose(context, /^DeepSeek/);
    await fillKey(context.canvasElement);
    await click(context.canvasElement, 'Save provider');
  },
};

/** A test of an endpoint of your own preselects what it serves. */
export const AddCompatibleDetected: Story = {
  decorators: page({
    'POST /api/catalog/provider-test': {
      data: {
        result: 'ok',
        model_count: 4,
        apis: ['chatCompletions', 'systemone'],
        decision_models: ['jev-1'],
      },
    },
  }),
  play: async (context) => {
    await choose(context, /^OpenAI-compatible/);
    const body = screenOf(context.canvasElement);
    fireEvent.change(await body.findByLabelText('Address'), {
      target: { value: 'https://models.example.com/v1' },
    });
    await click(context.canvasElement, 'Test connection');
    (await body.findByText('APIs it serves')).scrollIntoView({ block: 'start' });
  },
};

export const AddCompatibleWithProblems: Story = {
  decorators: page(),
  play: async (context) => {
    await choose(context, /^OpenAI-compatible/);
    await click(context.canvasElement, 'Save provider');
  },
};

export const AddKeyRefused: Story = {
  decorators: page({
    'POST /api/catalog/provider-test': { data: { result: 'key_refused' } },
  }),
  play: async (context) => {
    await openAdd(context);
    await fillKey(context.canvasElement);
    await click(context.canvasElement, 'Test connection');
  },
};

async function addAndSave(context: Parameters<Play>[0]) {
  await openAdd(context);
  await fillKey(context.canvasElement);
  await click(context.canvasElement, 'Save provider');
}

const created = { 'POST /api/catalog/providers': { data: ANTHROPIC } };

export const ModelsStep: Story = { decorators: page(created), play: addAndSave };

/** A provider of the list: its models are for Evo Harness. */
export const EvoModelsStep: Story = {
  decorators: page({
    ...created,
    'GET /api/catalog/provider-models': { data: LISTED_MODELS },
  }),
  play: addAndSave,
};

export const ModelsWaiting: Story = {
  decorators: page({
    ...created,
    'GET /api/catalog/providers': {
      data: [{ ...ANTHROPIC, status: 'pending' }],
      api_authoring: true,
    },
  }),
  play: addAndSave,
};

export const ModelsByHand: Story = {
  decorators: page({
    ...created,
    'GET /api/catalog/providers': {
      data: [{ ...ANTHROPIC, status: 'error', error: 'The endpoint has no model list.' }],
      api_authoring: true,
    },
    'GET /api/catalog/provider-models': { data: [] },
  }),
  play: addAndSave,
};

export const OfferResults: Story = {
  decorators: page({
    ...created,
    'POST /api/catalog/virtual-models': ({ body }: { body: unknown }) => {
      const { name } = body as { name: string };
      if (name === 'claude-opus-4-6') {
        return new Response(JSON.stringify({ code: 'resource_already_exists' }), { status: 409 });
      }
      if (name.startsWith('claude-preview')) {
        return new Response(JSON.stringify({ message: 'The gateway is busy.' }), { status: 502 });
      }
      return new Response(
        JSON.stringify({
          data: { ...(body as object), id: name, routes: [], created_at: '', updated_at: '' },
        }),
        { status: 201 },
      );
    },
  }),
  play: async (context) => {
    await addAndSave(context);
    const screen = screenOf(context.canvasElement);
    for (const box of await screen.findAllByRole('checkbox')) await userEvent.click(box);
    await click(context.canvasElement, 'Offer 3 models');
  },
};

export const Detail: Story = {
  decorators: page({
    'POST /api/catalog/providers/:name/test': { data: { result: 'ok', model_count: 3 } },
  }),
  play: async (context) => {
    await openProvider(context, /^Open provider .*anthropic/);
    await click(context.canvasElement, 'Test connection');
  },
};

export const DetailDeclared: Story = {
  decorators: page(),
  play: (context) => openProvider(context, /^Open provider AWS Bedrock/),
};

export const Edit: Story = {
  decorators: page(),
  play: async (context) => {
    await openProvider(context, /^Open provider .*openrouter/);
    await click(context.canvasElement, 'Edit');
    const address = await screenOf(context.canvasElement).findByRole('textbox', {
      name: 'Address',
    });
    fireEvent.change(address, { target: { value: 'https://openrouter.ai/api/v2' } });
  },
};

export const ReplaceKey: Story = {
  decorators: page(),
  play: async (context) => {
    await openProvider(context, /^Open provider .*anthropic/);
    await click(context.canvasElement, 'Replace key');
  },
};

export const DeleteRefused: Story = {
  decorators: page({
    'DELETE /api/catalog/providers/:name': () =>
      new Response(
        JSON.stringify({
          code: 'provider_in_use',
          details: { virtual_models: ['anthropic/claude-sonnet-4-6'] },
        }),
        { status: 409 },
      ),
  }),
  play: async (context) => {
    await openProvider(context, /^Open provider .*anthropic/);
    await click(context.canvasElement, 'Delete');
    const confirm = await screenOf(context.canvasElement).findByRole('dialog', {
      name: 'Delete provider',
    });
    await userEvent.click(within(confirm).getByRole('button', { name: 'Delete' }));
  },
};

const CLOUD: ProviderStatusWire = {
  ...ANTHROPIC,
  name: 'vertexai:vertexai',
  resource: 'vertexai',
  type: 'vertexai',
  preset: 'vertexai',
  display_name: 'Google Vertex AI',
  location: 'us-central1',
  vertexai: {
    project_id: 'made-up-project',
    location: 'us-central1',
    anthropic_location: 'us-east5',
  },
};

const WITH_HEADERS: ProviderStatusWire = {
  ...ANTHROPIC,
  headers: [{ name: 'anthropic-beta', value: 'context-1m-2025-08-07' }],
};

export const AddHeadersWithProblems: Story = {
  decorators: page(),
  play: async (context) => {
    await openAdd(context);
    await click(context.canvasElement, 'More settings');
    await click(context.canvasElement, 'Add header');
    const body = screenOf(context.canvasElement);
    fireEvent.change(await body.findByLabelText('Header 1 name'), {
      target: { value: 'authorization' },
    });
    (await body.findByRole('alert')).scrollIntoView({ block: 'center' });
  },
};

export const DetailCloud: Story = {
  args: { initialProviders: [CLOUD] },
  decorators: page({
    'GET /api/catalog/providers': { data: [CLOUD], api_authoring: true },
  }),
  play: (context) => openProvider(context, /^Open provider .*vertexai/i),
};

export const DetailHeaders: Story = {
  args: { initialProviders: [WITH_HEADERS] },
  decorators: page({
    'GET /api/catalog/providers': { data: [WITH_HEADERS], api_authoring: true },
  }),
  play: (context) => openProvider(context, /^Open provider .*anthropic/i),
};

export const ReplaceServiceAccountKey: Story = {
  ...DetailCloud,
  play: async (context) => {
    await openProvider(context, /^Open provider .*vertexai/i);
    await click(context.canvasElement, 'Replace service account key');
  },
};
