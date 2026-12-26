/** The add, offer and detail dialogs of console providers, against a mocked BFF. */
import { useState } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { renderWithProviders, server } from '@keelgate/test-utils';
import type { ProviderModel, ProviderStatusWire } from '../../../_services/catalog-server';
import { stubViewport } from '../../../_components/set-viewport';
import * as listed from '../../_utils/evo-providers';
import { ProvidersSection } from '../providers-section';

// Real, but open to a spy.
vi.mock('../../_utils/evo-providers', async (original) => ({ ...(await original<object>()) }));

const KEY = 'marker-marker-marker';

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
  vi.useRealTimers();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

function provider(overrides: Partial<ProviderStatusWire> = {}): ProviderStatusWire {
  return {
    name: 'compatible:anthropic',
    resource: 'anthropic',
    type: 'compatible',
    display_name: 'Anthropic',
    location: 'https://api.anthropic.com/v1',
    credential_mode: 'secret',
    status: 'ready',
    model_count: 2,
    source: 'api',
    preset: 'anthropic',
    enabled: true,
    credential_updated_at: '2026-12-20T10:00:00Z',
    version: 3,
    ...overrides,
  };
}

function model(id: string, overrides: Partial<ProviderModel> = {}): ProviderModel {
  return {
    provider: 'compatible:anthropic',
    model_id: id,
    display_name: id.toUpperCase(),
    family: 'anthropic',
    capabilities: ['chat'],
    aliases: [],
    input_modalities: ['text'],
    output_modalities: ['text'],
    dialects: ['anthropic', 'openai', 'responses'],
    harnesses: ['claude-code'],
    enabled: true,
    ...overrides,
  };
}

/** Records each body sent to a BFF route and answers it. */
function answer(
  method: 'get' | 'post' | 'put' | 'delete',
  path: string,
  reply: (body: unknown) => Response,
) {
  const bodies: unknown[] = [];
  server.use(
    http[method](path, async ({ request }) => {
      const body = await request
        .clone()
        .json()
        .catch(() => undefined);
      bodies.push(body);
      return reply(body);
    }),
  );
  return bodies;
}

function discovered(providers: ProviderStatusWire[], models: ProviderModel[]) {
  answer('get', '/api/catalog/providers', () => HttpResponse.json({ data: providers }));
  answer('get', '/api/catalog/provider-models', () => HttpResponse.json({ data: models }));
}

const keyInput = () => screen.getByLabelText(/^(API key|New API key)/) as HTMLInputElement;
/** Opens the list of Evo Harness and picks the provider of that name. */
async function choose(user: ReturnType<typeof userEvent.setup>, name: string) {
  await user.click(screen.getByRole('radio', { name: 'Evo Harness' }));
  await user.click(await screen.findByRole('combobox', { name: 'Search providers' }));
  await user.keyboard(`${name}{Enter}`);
}
const openRow = (user: ReturnType<typeof userEvent.setup>) =>
  user.click(screen.getByRole('row', { name: /^Open provider/ }));

describe('who may add a provider', () => {
  it.each([
    ['without the write scope', { scopes: ['platform:read'] }, true],
    ['with authoring off', {}, false],
  ])('shows no Add button %s', (_, options, apiAuthoring) => {
    renderWithProviders(
      <ProvidersSection providers={[]} apiAuthoring={apiAuthoring} />,
      options as { scopes?: string[] },
    );
    expect(screen.queryByRole('button', { name: /Add provider/ })).not.toBeInTheDocument();
    expect(screen.getByText(/kind: InferenceProvider/)).toBeInTheDocument();
  });
});

describe('adding a provider', () => {
  it('says when a model is already behind another virtual model', async () => {
    const user = userEvent.setup();
    discovered([provider()], [model('claude-a')]);
    answer('post', '/api/catalog/virtual-models', () =>
      HttpResponse.json({ code: 'conflict', message: 'x' }, { status: 409 }),
    );
    renderWithProviders(<ProvidersSection providers={[provider()]} apiAuthoring />);
    await openRow(user);
    await user.click(await screen.findByRole('button', { name: 'Offer models' }));
    await user.click(await screen.findByRole('checkbox'));
    await user.click(screen.getByRole('button', { name: 'Offer 1 model' }));
    expect(await screen.findByText(/already offered under another name/)).toBeInTheDocument();
    expect(screen.queryByText(/already exists/)).not.toBeInTheDocument();
  });

  it('asks for the key, tests, saves and offers the chosen models', async () => {
    const user = userEvent.setup();
    const onModelCreated = vi.fn();
    const onOpen = vi.fn();
    const tests = answer('post', '/api/catalog/provider-test', () =>
      HttpResponse.json({ data: { result: 'key_refused' } }),
    );
    const created = answer('post', '/api/catalog/providers', () =>
      HttpResponse.json({ data: provider({ status: 'pending' }) }, { status: 201 }),
    );
    discovered(
      [provider()],
      [
        model('claude-a', { pricing: {} as never }),
        model('claude-b.1'),
        model('claude-c', { harnesses: [] }),
      ],
    );
    let fail = true;
    const virtual = answer('post', '/api/catalog/virtual-models', (body) => {
      const { name } = body as { name: string };
      if (name === 'claude-b-1')
        return HttpResponse.json({ code: 'resource_already_exists' }, { status: 409 });
      if (name === 'claude-c' && fail) {
        fail = false;
        return HttpResponse.json({ message: 'try later' }, { status: 502 });
      }
      return HttpResponse.json(
        {
          data: {
            ...(body as object),
            id: `vm-${name}`,
            routes: [],
            created_at: '',
            updated_at: '',
          },
        },
        { status: 201 },
      );
    });

    renderWithProviders(
      <ProvidersSection
        providers={[]}
        apiAuthoring
        onModelCreated={onModelCreated}
        onOpenVirtualModel={onOpen}
      />,
    );
    await user.click(screen.getByRole('button', { name: /Add provider/ }));
    expect(screen.getByRole('textbox', { name: 'Name' })).toHaveValue('anthropic');
    expect(keyInput()).toHaveAttribute('type', 'password');
    expect(keyInput()).toHaveAttribute('autocomplete', 'off');

    await user.click(screen.getByRole('button', { name: 'Save provider' }));
    expect(screen.getByText('Enter the API key.')).toBeInTheDocument();
    expect(created).toHaveLength(0);

    await user.type(keyInput(), KEY);
    await user.click(screen.getByRole('button', { name: 'Test connection' }));
    expect(await screen.findByText(/The key was refused/)).toBeInTheDocument();
    expect(tests).toEqual([{ preset: 'anthropic', api_key: KEY }]);

    // A failed test does not block saving.
    await user.click(screen.getByRole('button', { name: 'Save provider' }));
    expect(await screen.findByText('Step 2 of 2: Models')).toBeInTheDocument();
    expect(created).toEqual([
      { name: 'anthropic', preset: 'anthropic', display_name: 'Anthropic', api_key: KEY },
    ]);
    expect(document.body.innerHTML).not.toContain(KEY);

    const boxes = await screen.findAllByRole('checkbox');
    expect(boxes).toHaveLength(3);
    for (const box of boxes) expect(box).not.toBeChecked();
    expect(screen.getByRole('button', { name: 'Offer models' })).toBeDisabled();
    // Each row names the harness of the provider, though the gateway translates to every API.
    const rows = screen.getAllByRole('listitem').map((row) => row.textContent);
    expect(rows.filter((row) => row.endsWith('Works with no harnessNo price'))).toHaveLength(1);
    expect(rows.filter((row) => row.includes('Works withClaude Code'))).toHaveLength(2);
    expect(rows.join()).not.toMatch(/Codex|Evo/);
    expect(screen.getByText(/does not count against budgets/)).toBeInTheDocument();

    await user.type(screen.getByRole('searchbox'), 'claude-c');
    expect(screen.getAllByRole('checkbox')).toHaveLength(1);
    await user.clear(screen.getByRole('searchbox'));
    for (const box of screen.getAllByRole('checkbox')) await user.click(box);
    await user.click(screen.getByRole('button', { name: 'Offer 3 models' }));

    expect(await screen.findByText('Offered as anthropic/claude-a')).toBeInTheDocument();
    expect(
      screen.getByText('anthropic/claude-b-1 already exists. It was left as it is.'),
    ).toBeInTheDocument();
    expect(screen.getByText('Not added. try later')).toBeInTheDocument();
    expect(virtual[0]).toMatchObject({
      family: 'anthropic',
      name: 'claude-a',
      display_name: 'CLAUDE-A',
      strategy: 'priority',
      enabled: true,
      routes: [{ provider: 'compatible:anthropic', model_id: 'claude-a', enabled: true }],
    });

    await user.click(screen.getByRole('button', { name: 'Try failed again' }));
    expect(await screen.findByText('Offered as anthropic/claude-c')).toBeInTheDocument();
    expect(virtual).toHaveLength(4);
    expect(onModelCreated).toHaveBeenCalledTimes(2);
    await user.click(screen.getByRole('button', { name: 'Open anthropic/claude-b-1' }));
    expect(onOpen).toHaveBeenCalledWith('anthropic/claude-b-1');
  }, 15_000);

  it('keeps the dialog on its second step when the first provider appears in the list', async () => {
    const user = userEvent.setup();
    answer('post', '/api/catalog/providers', () =>
      HttpResponse.json({ data: provider() }, { status: 201 }),
    );
    discovered([provider()], [model('claude-a')]);
    function Page() {
      const [providers, setProviders] = useState<ProviderStatusWire[]>([]);
      return (
        <ProvidersSection
          providers={providers}
          apiAuthoring
          onChanged={() => setProviders([provider()])}
        />
      );
    }
    renderWithProviders(<Page />);
    await user.click(screen.getByRole('button', { name: /Add provider/ }));
    await user.type(keyInput(), KEY);
    await user.click(screen.getByRole('button', { name: 'Save provider' }));
    expect(await screen.findByRole('checkbox', { name: 'CLAUDE-A' })).toBeInTheDocument();
    expect(screen.getByText('Step 2 of 2: Models')).toBeInTheDocument();
  });

  it('drops the key when the dialog closes or another provider is chosen', async () => {
    const user = userEvent.setup();
    renderWithProviders(<ProvidersSection providers={[]} apiAuthoring />);
    await user.click(screen.getByRole('button', { name: /Add provider/ }));
    await user.type(keyInput(), KEY);
    await choose(user, 'DeepSeek');
    expect(keyInput()).toHaveValue('');
    await user.type(keyInput(), KEY);
    await user.click(screen.getByRole('button', { name: 'Change provider' }));
    await user.keyboard('api.openai.com{Enter}');
    expect(keyInput()).toHaveValue('');
    await user.type(keyInput(), KEY);
    await user.click(screen.getByRole('radio', { name: 'Claude' }));
    expect(keyInput()).toHaveValue('');
    await user.type(keyInput(), KEY);
    await user.click(screen.getByRole('button', { name: 'Cancel' }));
    await user.click(screen.getByRole('button', { name: /Add provider/ }));
    expect(keyInput()).toHaveValue('');
  }, 15_000);

  it('says which name is taken', async () => {
    const user = userEvent.setup();
    answer('post', '/api/catalog/providers', () =>
      HttpResponse.json({ code: 'resource_exists', message: 'x' }, { status: 409 }),
    );
    renderWithProviders(<ProvidersSection providers={[]} apiAuthoring />);
    await user.click(screen.getByRole('button', { name: /Add provider/ }));
    await user.type(keyInput(), KEY);
    await user.click(screen.getByRole('button', { name: 'Save provider' }));
    expect(
      await screen.findByText(/A provider named anthropic already exists/),
    ).toBeInTheDocument();
    expect(keyInput()).toHaveValue(KEY);
  });

  it('removes the key from an error that repeats it', async () => {
    const user = userEvent.setup();
    answer('post', '/api/catalog/providers', () =>
      HttpResponse.json({ message: `bad key ${KEY}` }, { status: 400 }),
    );
    renderWithProviders(<ProvidersSection providers={[]} apiAuthoring />);
    await user.click(screen.getByRole('button', { name: /Add provider/ }));
    await user.type(keyInput(), KEY);
    await user.click(screen.getByRole('button', { name: 'Save provider' }));
    expect(await screen.findByText('bad key [redacted]')).toBeInTheDocument();
  });

  it('needs an address and an API for a compatible endpoint, then takes ids by hand', async () => {
    const user = userEvent.setup();
    const router = provider({
      name: 'compatible:compatible',
      resource: 'compatible',
      preset: 'compatible',
      status: 'error',
      error: 'The endpoint has no model list.',
      models: [],
      credential_updated_at: undefined,
    });
    const created = answer('post', '/api/catalog/providers', () =>
      HttpResponse.json({ data: router }, { status: 201 }),
    );
    let listed: ProviderModel[] = [];
    answer('get', '/api/catalog/providers', () => HttpResponse.json({ data: [router] }));
    answer('get', '/api/catalog/provider-models', () => HttpResponse.json({ data: listed }));
    const updated = answer('put', '/api/catalog/providers/compatible', () => {
      listed = [model('llama-3', { provider: 'compatible:compatible', dialects: ['openai'] })];
      return HttpResponse.json({ data: router });
    });

    renderWithProviders(<ProvidersSection providers={[]} apiAuthoring />);
    await user.click(screen.getByRole('button', { name: /Add provider/ }));
    await choose(user, 'OpenAI-compatible endpoint');
    await user.click(screen.getByRole('button', { name: 'Save provider' }));
    expect(screen.getByText('Enter the address.')).toBeInTheDocument();
    expect(screen.getByText('Choose at least one API.')).toBeInTheDocument();

    await user.type(screen.getByRole('textbox', { name: 'Address' }), 'https://llm.example/v1');
    await user.click(screen.getByRole('checkbox', { name: 'Chat Completions' }));
    await user.click(screen.getByRole('button', { name: 'Save provider' }));
    expect(await screen.findByText('The endpoint has no model list.')).toBeInTheDocument();
    expect(created).toEqual([
      {
        name: 'compatible',
        preset: 'compatible',
        base_url: 'https://llm.example/v1',
        apis: ['chatCompletions'],
      },
    ]);

    await user.type(screen.getByRole('textbox', { name: 'Model ids, one per line' }), 'llama-3');
    await user.click(screen.getByRole('button', { name: 'Use these ids' }));
    expect(await screen.findByRole('checkbox', { name: 'LLAMA-3' })).toBeInTheDocument();
    expect(updated).toEqual([
      { version: 3, display_name: 'Anthropic', enabled: true, models: ['llama-3'] },
    ]);
  });

  it('offers manual ids when discovery takes longer than 30 seconds', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const user = userEvent.setup({ advanceTimers: (ms) => vi.advanceTimersByTime(ms) });
    answer('post', '/api/catalog/providers', () =>
      HttpResponse.json({ data: provider({ status: 'pending' }) }, { status: 201 }),
    );
    discovered([provider({ status: 'pending' })], []);
    renderWithProviders(<ProvidersSection providers={[]} apiAuthoring />);
    await user.click(screen.getByRole('button', { name: /Add provider/ }));
    await user.type(keyInput(), KEY);
    await user.click(screen.getByRole('button', { name: 'Save provider' }));
    expect(await screen.findByText(/reading the models/)).toBeInTheDocument();
    await act(() => vi.advanceTimersByTimeAsync(34_000));
    expect(await screen.findByText(/has not listed the models/)).toBeInTheDocument();
    expect(screen.getByRole('textbox', { name: 'Model ids, one per line' })).toBeInTheDocument();
  });
});

describe('the providers of Evo Harness', () => {
  async function openList(user: ReturnType<typeof userEvent.setup>) {
    renderWithProviders(<ProvidersSection providers={[]} apiAuthoring />);
    await user.click(screen.getByRole('button', { name: /Add provider/ }));
    await user.click(screen.getByRole('radio', { name: 'Evo Harness' }));
    return screen.findByRole('combobox', { name: 'Search providers' });
  }
  const options = () => screen.getAllByRole('option').map((o) => o.textContent);

  it('offers Claude, OpenAI and Evo Harness', async () => {
    const user = userEvent.setup();
    renderWithProviders(<ProvidersSection providers={[]} apiAuthoring />);
    await user.click(screen.getByRole('button', { name: /Add provider/ }));
    expect(screen.getAllByRole('radio').map((r) => r.getAttribute('aria-label'))).toEqual([
      'Claude',
      'OpenAI',
      'Evo Harness',
    ]);
    expect(screen.getByRole('radio', { name: 'Claude' })).toBeChecked();
  });

  it.each([
    [
      'its card',
      (user: ReturnType<typeof userEvent.setup>) =>
        user.click(screen.getByRole('radio', { name: 'OpenAI' })),
    ],
    ['the list', (user: ReturnType<typeof userEvent.setup>) => choose(user, 'api.openai.com')],
  ])('saves OpenAI from %s as OpenAI, which is what prices it', async (_, pick) => {
    const user = userEvent.setup();
    const openai = provider({ name: 'compatible:openai', resource: 'openai', preset: 'openai' });
    const created = answer('post', '/api/catalog/providers', () =>
      HttpResponse.json({ data: openai }, { status: 201 }),
    );
    discovered([openai], [model('gpt-5.4', { provider: openai.name })]);
    renderWithProviders(<ProvidersSection providers={[]} apiAuthoring />);
    await user.click(screen.getByRole('button', { name: /Add provider/ }));
    await pick(user);
    await user.type(keyInput(), KEY);
    await user.click(screen.getByRole('button', { name: 'Save provider' }));
    expect(await screen.findByText('Step 2 of 2: Models')).toBeInTheDocument();
    expect(created).toEqual([
      { name: 'openai', display_name: 'OpenAI', preset: 'openai', api_key: KEY },
    ]);
  });

  it('finds a provider with the keyboard and asks for its key only', async () => {
    const user = userEvent.setup();
    const deepseek = provider({ name: 'compatible:deepseek', resource: 'deepseek' });
    const tests = answer('post', '/api/catalog/provider-test', () =>
      // What a test finds changes nothing here: the list knows what the provider serves.
      HttpResponse.json({ data: { result: 'ok', model_count: 2, apis: ['responses'] } }),
    );
    const created = answer('post', '/api/catalog/providers', () =>
      HttpResponse.json({ data: deepseek }, { status: 201 }),
    );
    discovered([deepseek], [model('deepseek-chat', { provider: deepseek.name })]);

    const search = await openList(user);
    expect(options()[0]).toMatch(/^Xiaomi MiMo/);
    expect(screen.getByRole('group', { name: 'Recommended' })).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Save provider' })).not.toBeInTheDocument();

    await user.click(search);
    await user.keyboard('api.deepseek{Enter}');
    expect(screen.getByRole('button', { name: 'Change provider' })).toHaveFocus();
    expect(screen.queryByRole('textbox', { name: 'Name' })).not.toBeInTheDocument();
    expect(screen.queryByRole('textbox', { name: 'Address' })).not.toBeInTheDocument();
    const link = screen.getByRole('link', { name: 'Get an API key' });
    expect(link).toHaveAttribute('href', 'https://platform.deepseek.com/api_keys');
    expect(link).toHaveAttribute('rel', 'noopener noreferrer');

    await user.click(screen.getByRole('button', { name: 'Save provider' }));
    expect(screen.getByText('Enter the API key.')).toBeInTheDocument();
    await user.type(keyInput(), KEY);
    await user.click(screen.getByRole('button', { name: 'Test connection' }));
    expect(await screen.findByText(/It works/)).toBeInTheDocument();
    const connection = {
      preset: 'compatible',
      api_key: KEY,
      base_url: 'https://api.deepseek.com',
      apis: ['chatCompletions'],
    };
    expect(tests).toEqual([connection]);
    await user.click(screen.getByRole('button', { name: 'Save provider' }));
    expect(await screen.findByText('Step 2 of 2: Models')).toBeInTheDocument();
    expect(created).toEqual([{ name: 'deepseek', display_name: 'DeepSeek', ...connection }]);
    expect(document.body.innerHTML).not.toContain(KEY);
  }, 15_000);

  it('goes back to the search, and offers an endpoint of your own when nothing matches', async () => {
    const user = userEvent.setup();
    await user.click(await openList(user));
    await user.keyboard('minimax{Enter}');
    await user.click(screen.getByRole('button', { name: 'Change provider' }));
    const search = await screen.findByRole('combobox', { name: 'Search providers' });
    expect(search).toHaveFocus();
    await user.keyboard('no such provider');
    expect(screen.getByText(/No provider in the list matches/)).toBeInTheDocument();
    expect(options()).toEqual(['OpenAI-compatible endpointAn address you enter']);
    await user.click(screen.getByRole('option'));
    expect(screen.getByRole('textbox', { name: 'Address' })).toHaveValue('');
    expect(screen.getByLabelText(/^API key \(optional\)/)).toBeInTheDocument();
  });

  it('shows the name when it is taken, and lets it be changed', async () => {
    const user = userEvent.setup();
    let taken = true;
    const created = answer('post', '/api/catalog/providers', () =>
      taken
        ? HttpResponse.json({ code: 'resource_exists', message: 'x' }, { status: 409 })
        : HttpResponse.json({ data: provider() }, { status: 201 }),
    );
    discovered([provider()], []);
    await user.click(await openList(user));
    await user.keyboard('minimax{Enter}');
    await user.type(keyInput(), KEY);
    await user.click(screen.getByRole('button', { name: 'Save provider' }));
    expect(await screen.findByText(/A provider named minimax already exists/)).toBeInTheDocument();
    taken = false;
    await user.type(screen.getByRole('textbox', { name: 'Name' }), '-2');
    expect(screen.getByRole('textbox', { name: 'Name' })).toHaveValue('minimax-2');
    await user.click(screen.getByRole('button', { name: 'Save provider' }));
    expect(await screen.findByText('Step 2 of 2: Models')).toBeInTheDocument();
    expect(created[1]).toMatchObject({
      name: 'minimax-2',
      base_url: 'https://api.minimax.io/anthropic/v1',
      apis: ['messages'],
    });
  }, 15_000);

  it('says when the list cannot be loaded, and loads it again', async () => {
    const user = userEvent.setup();
    vi.spyOn(listed, 'loadListedProviders').mockRejectedValueOnce(new Error('offline'));
    renderWithProviders(<ProvidersSection providers={[]} apiAuthoring />);
    await user.click(screen.getByRole('button', { name: /Add provider/ }));
    await user.click(screen.getByRole('radio', { name: 'Evo Harness' }));
    expect(
      await screen.findByText('The list of providers could not be loaded.'),
    ).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Try again' }));
    expect(await screen.findByRole('option', { name: /^DeepSeek/ })).toBeInTheDocument();
  });
});

describe('a saved provider', () => {
  function render(p: ProviderStatusWire = provider(), onOpen = vi.fn(), onChanged = vi.fn()) {
    renderWithProviders(
      <ProvidersSection
        providers={[p]}
        apiAuthoring
        onChanged={onChanged}
        onOpenVirtualModel={onOpen}
      />,
    );
    return { onOpen, onChanged };
  }

  it('has no edit actions when it is declared in files', async () => {
    const user = userEvent.setup();
    render(provider({ source: 'declared' }));
    await openRow(user);
    const dialog = screen.getByRole('dialog');
    expect(within(dialog).getByText('Managed in files')).toBeInTheDocument();
    for (const name of ['Test connection', 'Edit', 'Replace API key', 'Disable', 'Delete']) {
      expect(within(dialog).queryByRole('button', { name })).not.toBeInTheDocument();
    }
    expect(within(dialog).getByRole('button', { name: 'Offer models' })).toBeInTheDocument();
  });

  it('tests with the stored key and disables with its version', async () => {
    const user = userEvent.setup();
    const tests = answer('post', '/api/catalog/providers/anthropic/test', () =>
      HttpResponse.json({ data: { result: 'ok', model_count: 2 } }),
    );
    const updates = answer('put', '/api/catalog/providers/anthropic', () =>
      HttpResponse.json({ data: provider({ enabled: false }) }),
    );
    const { onChanged } = render();
    await openRow(user);
    expect(screen.getByText(/Last changed/)).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Test connection' }));
    expect(await screen.findByText('It works. Found 2 models.')).toBeInTheDocument();
    expect(tests).toEqual([{}]);
    await user.click(screen.getByRole('button', { name: 'Disable' }));
    await waitFor(() => expect(onChanged).toHaveBeenCalled());
    expect(updates).toEqual([
      { version: 3, display_name: 'Anthropic', enabled: false, models: [] },
    ]);
  });

  it('tests a new key before it replaces the old one', async () => {
    const user = userEvent.setup();
    const tests = answer('post', '/api/catalog/providers/anthropic/test', () =>
      HttpResponse.json({ data: { result: 'ok', model_count: 1 } }),
    );
    const saves = answer('put', '/api/catalog/providers/anthropic/credential', () =>
      HttpResponse.json({ data: provider() }),
    );
    render();
    await openRow(user);
    await user.click(screen.getByRole('button', { name: 'Replace API key' }));
    await user.type(keyInput(), KEY);
    await user.click(screen.getByRole('button', { name: 'Test new key' }));
    expect(await screen.findByText('It works. Found 1 model.')).toBeInTheDocument();
    expect(tests).toEqual([{ api_key: KEY }]);
    await user.click(screen.getByRole('button', { name: 'Save key' }));
    expect(await screen.findByRole('button', { name: 'Replace API key' })).toBeInTheDocument();
    expect(saves).toEqual([{ api_key: KEY }]);
    expect(document.body.innerHTML).not.toContain(KEY);
  });

  it('asks for the key again when the address changes', async () => {
    const user = userEvent.setup();
    const updates = answer('put', '/api/catalog/providers/anthropic', () =>
      HttpResponse.json({ data: provider() }),
    );
    render(provider({ preset: 'compatible', apis: ['messages'] }));
    await openRow(user);
    await user.click(screen.getByRole('button', { name: 'Edit' }));
    expect(screen.queryByLabelText('API key')).not.toBeInTheDocument();
    const address = screen.getByRole('textbox', { name: 'Address' });
    await user.clear(address);
    await user.type(address, 'https://other.example/v1');
    await user.click(screen.getByRole('button', { name: 'Save changes' }));
    expect(screen.getByText('Enter the API key for the new address.')).toBeInTheDocument();
    expect(updates).toHaveLength(0);
    await user.type(keyInput(), KEY);
    await user.click(screen.getByRole('button', { name: 'Save changes' }));
    await waitFor(() => expect(updates).toHaveLength(1));
    expect(updates[0]).toMatchObject({
      base_url: 'https://other.example/v1',
      api_key: KEY,
      version: 3,
    });
  });

  it('names the models that keep it from being deleted', async () => {
    const user = userEvent.setup();
    answer('delete', '/api/catalog/providers/anthropic', () =>
      HttpResponse.json(
        {
          code: 'provider_in_use',
          details: { virtual_models: ['anthropic/claude-sonnet-4-6'] },
        },
        { status: 409 },
      ),
    );
    const { onOpen } = render();
    await openRow(user);
    await user.click(screen.getByRole('button', { name: 'Delete' }));
    const confirm = screen.getByRole('dialog', { name: 'Delete provider' });
    await user.click(within(confirm).getByRole('button', { name: 'Delete' }));
    await user.click(
      await screen.findByRole('button', { name: 'Open anthropic/claude-sonnet-4-6' }),
    );
    expect(onOpen).toHaveBeenCalledWith('anthropic/claude-sonnet-4-6');
  });
});

describe('adding a decision provider', () => {
  async function open(user: ReturnType<typeof userEvent.setup>, name: string) {
    renderWithProviders(<ProvidersSection providers={[]} apiAuthoring />);
    await user.click(screen.getByRole('button', { name: /Add provider/ }));
    await choose(user, name);
  }

  it('preselects what the test found and saves the named decision models', async () => {
    const user = userEvent.setup();
    const tests = answer('post', '/api/catalog/provider-test', () =>
      HttpResponse.json({
        data: { result: 'ok', model_count: 2, apis: ['chatCompletions', 'systemone'] },
      }),
    );
    const created = answer('post', '/api/catalog/providers', () =>
      HttpResponse.json({ data: provider({ status: 'pending' }) }, { status: 201 }),
    );
    discovered([], []);
    await open(user, 'OpenAI-compatible');
    await user.type(screen.getByLabelText('Address'), 'https://models.example.com/v1');
    await user.click(screen.getByRole('button', { name: 'Test connection' }));
    expect(await screen.findByRole('checkbox', { name: 'Decisions' })).toBeChecked();
    expect(screen.getByRole('checkbox', { name: 'Chat Completions' })).toBeChecked();
    expect(tests).toEqual([{ preset: 'compatible', base_url: 'https://models.example.com/v1' }]);

    await user.type(screen.getByLabelText(/Other decision models/), 'clef');
    await user.click(screen.getByRole('button', { name: 'Save provider' }));
    await waitFor(() => expect(created).toHaveLength(1));
    expect(created[0]).toMatchObject({
      preset: 'compatible',
      apis: ['chatCompletions', 'systemone'],
      decision_models: ['clef'],
    });
  });

  it('fills in TypeSafe and asks for its key', async () => {
    const user = userEvent.setup();
    const created = answer('post', '/api/catalog/providers', () =>
      HttpResponse.json({ data: provider({ status: 'pending' }) }, { status: 201 }),
    );
    discovered([], []);
    await open(user, 'TypeSafe');
    await user.click(screen.getByRole('button', { name: 'Save provider' }));
    expect(screen.getByText('Enter the API key.')).toBeInTheDocument();
    await user.type(keyInput(), KEY);
    await user.click(screen.getByRole('button', { name: 'Save provider' }));
    await waitFor(() => expect(created).toHaveLength(1));
    expect(created[0]).toMatchObject({
      name: 'typesafe',
      preset: 'compatible',
      display_name: 'TypeSafe',
      base_url: 'https://api.typesafe.ai/v1',
      apis: ['systemone'],
    });
  });
});
