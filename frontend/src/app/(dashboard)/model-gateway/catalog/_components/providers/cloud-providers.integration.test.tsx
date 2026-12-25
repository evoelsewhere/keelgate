/** Saved cloud providers and extra headers, against a mocked BFF. */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { renderWithProviders, server } from '@keelgate/test-utils';
import type { ProviderStatusWire } from '../../../_services/catalog-server';
import { stubViewport } from '../../../_components/set-viewport';
import { WRONG_KEY_FILE } from '../../_utils/cloud-providers';
import { ProvidersSection } from '../providers-section';

// Made up, and plainly so: none of these is a credential.
const SECRET = 'marker-marker-marker';
const KEY_ID = 'made-up-key-id';
const EMAIL = 'gateway@made-up-project.example';
const PRIVATE = 'marker-private-marker-private';
const ACCOUNT = JSON.stringify({
  type: 'service_account',
  project_id: 'made-up-project',
  client_email: EMAIL,
  private_key: PRIVATE,
});

// jsdom has no ResizeObserver, which the radio group measures with.
class ResizeObserverStub {
  observe() {}
  unobserve() {}
  disconnect() {}
}

beforeEach(() => {
  vi.stubGlobal('ResizeObserver', ResizeObserverStub);
  // jsdom has no layout, so the list cannot scroll to the option in view.
  Element.prototype.scrollIntoView = vi.fn();
  stubViewport(true);
});
afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

type User = ReturnType<typeof userEvent.setup>;

function provider(overrides: Partial<ProviderStatusWire>): ProviderStatusWire {
  return {
    name: `${overrides.type}:${overrides.resource}`,
    resource: 'x',
    type: 'compatible',
    credential_mode: 'secret',
    status: 'ready',
    model_count: 0,
    source: 'api',
    enabled: true,
    credential_updated_at: '2026-12-20T10:00:00Z',
    version: 3,
    ...overrides,
  };
}

const BEDROCK = provider({
  type: 'bedrock',
  preset: 'bedrock',
  resource: 'bedrock',
  display_name: 'AWS Bedrock',
  location: 'us-east-1',
  bedrock: {
    region: 'us-east-1',
    assume_role_arn: 'arn:aws:iam::123456789012:role/gateway',
    external_id: 'made-up-external',
  },
});
const VERTEX = provider({
  type: 'vertexai',
  preset: 'vertexai',
  resource: 'vertexai',
  display_name: 'Google Vertex AI',
  vertexai: {
    project_id: 'made-up-project',
    location: 'us-central1',
    anthropic_location: 'us-east5',
  },
});
const AZURE = provider({
  type: 'azure',
  preset: 'azure',
  resource: 'azure',
  display_name: 'Azure',
  azure: { endpoint: 'https://made-up.openai.azure.com', api_version: '2024-10-21' },
});
const ANTHROPIC = provider({
  type: 'compatible',
  preset: 'anthropic',
  resource: 'anthropic',
  display_name: 'Anthropic',
  headers: [{ name: 'anthropic-beta', value: 'one' }],
});

function answer(method: 'get' | 'post' | 'put', path: string, reply: () => Response) {
  const bodies: unknown[] = [];
  server.use(
    http[method](path, async ({ request }) => {
      bodies.push(
        await request
          .clone()
          .json()
          .catch(() => undefined),
      );
      return reply();
    }),
  );
  return bodies;
}

const field = (name: string | RegExp) => screen.getByLabelText(name) as HTMLInputElement;
const press = (user: User, name: string | RegExp) =>
  user.click(screen.getByRole('button', { name }));

async function openAdd(user: User) {
  answer('get', '/api/catalog/providers', () => HttpResponse.json({ data: [] }));
  answer('get', '/api/catalog/provider-models', () => HttpResponse.json({ data: [] }));
  renderWithProviders(<ProvidersSection providers={[]} apiAuthoring />);
  await press(user, /Add provider/);
}

async function openSaved(user: User, p: ProviderStatusWire) {
  renderWithProviders(<ProvidersSection providers={[p]} apiAuthoring />);
  await user.click(screen.getByRole('row', { name: /^Open provider/ }));
}

const saveRoutes = (p: ProviderStatusWire) => ({
  tests: answer('post', '/api/catalog/provider-test', () =>
    HttpResponse.json({ data: { result: 'key_refused' } }),
  ),
  created: answer('post', '/api/catalog/providers', () =>
    HttpResponse.json({ data: { ...p, status: 'pending' } }, { status: 201 }),
  ),
});

/** Tests, meets a refusal, saves all the same, and returns what was sent. */
async function testAndSave(user: User, routes: ReturnType<typeof saveRoutes>) {
  await press(user, 'Test connection');
  expect(await screen.findByText(/The key was refused/)).toBeInTheDocument();
  await press(user, 'Save provider');
  expect(await screen.findByText('Step 2 of 2: Models')).toBeInTheDocument();
  return { tested: routes.tests[0], created: routes.created[0] };
}

describe('adding a cloud provider by its API key', () => {
  async function choose(user: User, search: string) {
    await openAdd(user);
    await user.click(screen.getByRole('radio', { name: 'Evo Harness' }));
    await user.click(await screen.findByRole('combobox', { name: 'Search providers' }));
    await user.keyboard(`${search}{Enter}`);
  }

  it('asks Bedrock for a region and an API key', async () => {
    const user = userEvent.setup();
    const routes = saveRoutes(BEDROCK);
    await choose(user, 'Amazon Bedrock');
    await press(user, 'Save provider');
    expect(screen.getByText('Enter the region.')).toBeInTheDocument();
    expect(screen.getByText('Enter the API key.')).toBeInTheDocument();
    await press(user, 'us-west-2');
    await user.type(field('API key'), SECRET);
    const sent = await testAndSave(user, routes);
    const connection = { preset: 'bedrock', api_key: SECRET, bedrock: { region: 'us-west-2' } };
    expect(sent.tested).toEqual(connection);
    expect(sent.created).toEqual({
      name: 'bedrock',
      display_name: 'Amazon Bedrock',
      ...connection,
    });
    expect(document.body.innerHTML).not.toContain(SECRET);
  }, 15_000);

  it('asks Foundry for a resource, its deployments and a key', async () => {
    const user = userEvent.setup();
    const routes = saveRoutes(AZURE);
    await choose(user, 'Microsoft Foundry');
    await press(user, 'Save provider');
    expect(screen.getByText('Enter the resource.')).toBeInTheDocument();
    expect(screen.getByText('Enter at least one deployment.')).toBeInTheDocument();
    await user.type(field('Resource'), 'made-up');
    await user.type(field('Deployments, one per line'), 'gpt-5.1{Enter}claude-of-mine');
    await user.type(field('API key'), SECRET);
    const sent = await testAndSave(user, routes);
    const connection = {
      preset: 'azure',
      api_key: SECRET,
      azure: {
        endpoint: 'https://made-up.services.ai.azure.com',
        api_version: 'v1',
        anthropic_endpoint: 'https://made-up.services.ai.azure.com/anthropic',
      },
    };
    expect(sent.tested).toEqual(connection);
    expect(sent.created).toEqual({
      name: 'foundry',
      display_name: 'Microsoft Foundry',
      models: ['gpt-5.1', 'claude-of-mine'],
      ...connection,
    });
  }, 15_000);

  it('asks Vertex AI for a key only', async () => {
    const user = userEvent.setup();
    const routes = saveRoutes(VERTEX);
    await choose(user, 'Google Vertex AI');
    expect(screen.getByText(/reaches the Gemini models only, not Claude/)).toBeInTheDocument();
    await user.type(field('API key'), SECRET);
    const sent = await testAndSave(user, routes);
    expect(sent.created).toEqual({
      name: 'vertexai',
      display_name: 'Google Vertex AI',
      preset: 'compatible',
      api_key: SECRET,
      base_url: 'https://aiplatform.googleapis.com/v1/publishers/google',
      apis: ['generateContent'],
    });
  }, 15_000);
});

describe('a saved cloud provider', () => {
  const routes = (p: ProviderStatusWire) => ({
    updates: answer('put', `/api/catalog/providers/${p.resource}`, () =>
      HttpResponse.json({ data: p }),
    ),
    tests: answer('post', `/api/catalog/providers/${p.resource}/test`, () =>
      HttpResponse.json({ data: { result: 'ok', model_count: 4 } }),
    ),
    saves: answer('put', `/api/catalog/providers/${p.resource}/credential`, () =>
      HttpResponse.json({ data: p }),
    ),
  });

  /** Disables the provider and saves an edit that changes no setting: neither sends a block. */
  async function disableAndRename(user: User, updates: unknown[], p: ProviderStatusWire) {
    await press(user, 'Disable');
    await waitFor(() => expect(updates).toHaveLength(1));
    expect(updates[0]).toEqual({
      version: 3,
      display_name: p.display_name,
      enabled: false,
      models: [],
    });
    await press(user, 'Edit');
    await user.type(field('Display name'), ' two');
    await press(user, 'Save changes');
    await waitFor(() => expect(updates).toHaveLength(2));
    expect(updates[1]).toEqual({
      version: 3,
      display_name: `${p.display_name} two`,
      enabled: true,
      models: [],
    });
  }

  it('shows, edits, disables and replaces the access key of Bedrock', async () => {
    const user = userEvent.setup();
    const sent = routes(BEDROCK);
    await openSaved(user, BEDROCK);
    const dialog = screen.getByRole('dialog');
    for (const value of [
      'us-east-1',
      'arn:aws:iam::123456789012:role/gateway',
      'made-up-external',
      'Credential',
    ]) {
      expect(within(dialog).getByText(value)).toBeInTheDocument();
    }
    await disableAndRename(user, sent.updates, BEDROCK);

    await press(user, 'Edit');
    await press(user, 'eu-central-1');
    await press(user, 'Save changes');
    await waitFor(() => expect(sent.updates).toHaveLength(3));
    expect(sent.updates[2]).toMatchObject({
      bedrock: {
        region: 'eu-central-1',
        assume_role_arn: 'arn:aws:iam::123456789012:role/gateway',
        external_id: 'made-up-external',
      },
    });
    expect(sent.updates[2]).not.toHaveProperty('aws_key');

    await press(user, 'Replace credential');
    await press(user, 'Access key');
    await user.type(field('New access key id'), KEY_ID);
    await user.type(field('New secret access key'), SECRET);
    await press(user, 'Test new key');
    expect(await screen.findByText('It works. Found 4 models.')).toBeInTheDocument();
    await press(user, 'Save key');
    await screen.findByRole('button', { name: 'Replace credential' });
    const credential = { aws_key: { access_key_id: KEY_ID, secret_access_key: SECRET } };
    expect(sent.tests).toEqual([credential]);
    expect(sent.saves).toEqual([credential]);
    expect(document.body.innerHTML).not.toContain(SECRET);
  }, 20_000);

  it('gives Bedrock an API key in place of its access key', async () => {
    const user = userEvent.setup();
    const sent = routes(BEDROCK);
    await openSaved(user, BEDROCK);
    await press(user, 'Replace credential');
    await user.type(field('New API key'), SECRET);
    await press(user, 'Save key');
    await screen.findByRole('button', { name: 'Replace credential' });
    expect(sent.saves).toEqual([{ api_key: SECRET }]);
  });

  it('shows, disables and replaces the service account key of Vertex AI', async () => {
    const user = userEvent.setup();
    const sent = routes(VERTEX);
    await openSaved(user, VERTEX);
    for (const value of ['made-up-project', 'us-central1', 'us-east5']) {
      expect(screen.getByText(value)).toBeInTheDocument();
    }
    await press(user, 'Test connection');
    expect(await screen.findByText('It works. Found 4 models.')).toBeInTheDocument();
    await disableAndRename(user, sent.updates, VERTEX);

    await press(user, 'Replace service account key');
    await user.click(field('New service account key'));
    await user.paste(ACCOUNT);
    await press(user, 'Test new key');
    await waitFor(() => expect(sent.tests).toHaveLength(2));
    await press(user, 'Save key');
    await screen.findByRole('button', { name: 'Replace service account key' });
    expect(sent.tests).toEqual([{}, { service_account_key: ACCOUNT }]);
    expect(sent.saves).toEqual([{ service_account_key: ACCOUNT }]);
    expect(document.body.innerHTML).not.toContain(PRIVATE);
  }, 20_000);

  it('reads a new service account key from a file, shows whose it is and never the key', async () => {
    const user = userEvent.setup();
    routes(VERTEX);
    await openSaved(user, VERTEX);
    await press(user, 'Replace service account key');
    const file = field('New service account key, file');

    await user.upload(file, new File(['{"type":"other"}'], 'a.json', { type: 'application/json' }));
    expect(await screen.findByText(WRONG_KEY_FILE)).toBeInTheDocument();

    await user.upload(file, new File([ACCOUNT], 'key.json', { type: 'application/json' }));
    expect(await screen.findByText(EMAIL)).toBeInTheDocument();
    expect(screen.queryByText(WRONG_KEY_FILE)).not.toBeInTheDocument();
    expect(document.body.innerHTML).not.toContain(PRIVATE);

    await press(user, 'Use another key');
    expect(field('New service account key')).toHaveValue('');
  });

  it('asks for the Azure key again when an endpoint changes', async () => {
    const user = userEvent.setup();
    const sent = routes(AZURE);
    await openSaved(user, AZURE);
    expect(screen.getByText('https://made-up.openai.azure.com')).toBeInTheDocument();
    await disableAndRename(user, sent.updates, AZURE);

    await press(user, 'Edit');
    expect(screen.queryByLabelText('API key')).not.toBeInTheDocument();
    await press(user, 'More settings');
    await user.type(field(/Endpoint of Claude models/), 'https://claude.made-up.example');
    await press(user, 'Save changes');
    expect(screen.getByText('Enter the API key for the new address.')).toBeInTheDocument();
    expect(sent.updates).toHaveLength(2);
    await user.type(field('API key'), SECRET);
    await press(user, 'Save changes');
    await waitFor(() => expect(sent.updates).toHaveLength(3));
    expect(sent.updates[2]).toMatchObject({
      api_key: SECRET,
      azure: {
        endpoint: 'https://made-up.openai.azure.com',
        api_version: '2024-10-21',
        anthropic_endpoint: 'https://claude.made-up.example',
      },
    });

    await press(user, 'Replace API key');
    await user.type(field('New API key'), SECRET);
    await press(user, 'Save key');
    await screen.findByRole('button', { name: 'Replace API key' });
    expect(sent.saves).toEqual([{ api_key: SECRET }]);
  }, 20_000);
});

describe('extra headers', () => {
  it('checks each row, then tests and saves the filled ones', async () => {
    const user = userEvent.setup();
    const routes = saveRoutes(ANTHROPIC);
    await openAdd(user);
    await user.type(field('API key'), SECRET);
    await press(user, 'More settings');
    expect(screen.getByText(/not for secrets/)).toBeInTheDocument();
    await press(user, 'Add header');
    await user.type(field('Header 1 name'), 'x-api-key');
    expect(screen.getByRole('alert')).toHaveTextContent('The gateway sets x-api-key itself.');
    await press(user, 'Save provider');
    expect(routes.created).toHaveLength(0);
    await user.clear(field('Header 1 name'));
    await user.type(field('Header 1 name'), 'anthropic-beta');
    await user.type(field('Header 1 value'), 'one');
    await press(user, 'Add header');
    await press(user, 'Add header');
    await press(user, 'Remove header 3');

    const sent = await testAndSave(user, routes);
    const headers = [{ name: 'anthropic-beta', value: 'one' }];
    expect(sent.tested).toEqual({ preset: 'anthropic', api_key: SECRET, headers });
    expect(sent.created).toMatchObject({ headers });
  }, 15_000);

  it('are sent on edit only when changed, and an empty list clears them', async () => {
    const user = userEvent.setup();
    const updates = answer('put', '/api/catalog/providers/anthropic', () =>
      HttpResponse.json({ data: ANTHROPIC }),
    );
    await openSaved(user, ANTHROPIC);
    expect(screen.getByText('anthropic-beta: one')).toBeInTheDocument();
    await press(user, 'Edit');
    await press(user, 'Save changes');
    await waitFor(() => expect(updates).toHaveLength(1));
    expect(updates[0]).not.toHaveProperty('headers');

    await press(user, 'Edit');
    await press(user, 'More settings');
    await press(user, 'Remove header anthropic-beta');
    await press(user, 'Save changes');
    await waitFor(() => expect(updates).toHaveLength(2));
    expect(updates[1]).toMatchObject({ headers: [] });
  });
});
