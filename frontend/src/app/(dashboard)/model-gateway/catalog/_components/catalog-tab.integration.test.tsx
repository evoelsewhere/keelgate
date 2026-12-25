/** Integration tests for the catalog page: its primary action and its price sync line. */
import { describe, expect, it, vi, afterEach, beforeEach } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { renderWithProviders, server } from '@keelgate/test-utils';
import { stubViewport } from '../../_components/set-viewport';
import { PRICING_ENTRIES, PROVIDER_MODELS } from '../../_components/model-mock-data';
import type { ProviderModel, ProviderStatusWire } from '../../_services/catalog-server';
import { CatalogTab } from './catalog-tab';
import type { SyncSummary } from './sync-status-banner';

vi.mock('../../../_components/permissions-provider', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../../_components/permissions-provider')>()),
  useHasScope: () => true,
}));

beforeEach(() => stubViewport(true));
afterEach(() => vi.restoreAllMocks());

const SYNC: SyncSummary = {
  lastSyncedAt: '2026-10-01T02:00:00Z',
  modelsWithPricing: 19,
  pricingFetchFailed: false,
  isStale: false,
};

function view(sync: SyncSummary = SYNC, apiAuthoring = true) {
  return renderWithProviders(
    <CatalogTab
      initialVirtualModels={[]}
      initialProviderModels={[]}
      initialProviders={[]}
      syncSummary={sync}
      apiAuthoring={apiAuthoring}
    />,
  );
}

const PROVIDER = {
  name: 'anthropic',
  status: 'ready',
  model_count: 0,
  credential_mode: 'API key',
} as ProviderStatusWire;

const newModel = () => screen.queryByRole('button', { name: 'New virtual model' });

describe('the catalog header', () => {
  it('offers a new virtual model on the first tab only', async () => {
    const user = userEvent.setup();
    view();
    expect(newModel()).toBeInTheDocument();
    await user.click(screen.getByRole('tab', { name: /^Provider models/ }));
    expect(newModel()).not.toBeInTheDocument();
  });

  it('offers a new provider on the Providers tab only', async () => {
    const user = userEvent.setup();
    renderWithProviders(
      <CatalogTab
        initialVirtualModels={[]}
        initialProviderModels={[]}
        initialProviders={[PROVIDER]}
        syncSummary={SYNC}
        providerAuthoring
      />,
    );
    const addProvider = () => screen.queryByRole('button', { name: 'Add provider' });
    expect(addProvider()).not.toBeInTheDocument();
    await user.click(screen.getByRole('tab', { name: /^Providers/ }));
    expect(newModel()).not.toBeInTheDocument();
    await user.click(addProvider()!);
    expect(await screen.findByRole('dialog')).toHaveTextContent('Add provider');
  });

  it('opens the editor from it', async () => {
    const user = userEvent.setup();
    view();
    await user.click(newModel()!);
    expect(await screen.findByRole('dialog')).toHaveTextContent('New virtual model');
  });

  it('offers none where virtual models come from git only', () => {
    view(SYNC, false);
    expect(newModel()).not.toBeInTheDocument();
  });

  it('says when the prices were synced', () => {
    view();
    expect(screen.getByText(/^Prices synced Oct 1, 2026, 0 of 0 models/)).toBeInTheDocument();
  });

  it('says the prices are out of date, and since when', () => {
    view({ ...SYNC, isStale: true });
    expect(
      screen.getByText('Prices are out of date. Last synced Oct 1, 2026.'),
    ).toBeInTheDocument();
  });
});

/** A model with own prices of 1.25 and 10 over synced ones of 1.5 and 12. */
const GPT: ProviderModel = {
  ...PROVIDER_MODELS[0]!,
  provider: 'azure',
  model_id: 'gpt-5',
  display_name: 'GPT-5',
  enabled: true,
  pricing: PRICING_ENTRIES.find((p) => p.model_id === 'gpt-5')!,
};

/** The gateway with one provider model. It keeps what it is sent, as the real one does. */
function gateway(first: ProviderModel = GPT) {
  const state = { model: first, bodies: [] as Record<string, number | null>[], refuse: '' };
  server.use(
    http.get('/api/catalog/provider-models', () => HttpResponse.json({ data: [state.model] })),
    http.get('/api/catalog/providers', () => HttpResponse.json({ data: [PROVIDER] })),
    http.get('/api/catalog/virtual-models', () => HttpResponse.json({ data: [] })),
    http.put('/api/catalog/provider-models/azure/gpt-5', async ({ request }) => {
      state.model = { ...state.model, ...((await request.json()) as { enabled: boolean }) };
      return HttpResponse.json({ data: null });
    }),
    http.put('/api/catalog/pricing/azure/gpt-5/override', async ({ request }) => {
      const body = (await request.json()) as Record<string, number | null>;
      state.bodies.push(body);
      if (state.refuse !== '') {
        return HttpResponse.json(
          { code: 'incomplete_override', message: state.refuse },
          { status: 400 },
        );
      }
      const p = state.model.pricing!;
      const input =
        'input_cost_per_1m' in body ? body.input_cost_per_1m : p.override_input_cost_per_1m;
      const output =
        'output_cost_per_1m' in body ? body.output_cost_per_1m : p.override_output_cost_per_1m;
      state.model = {
        ...state.model,
        pricing: {
          ...p,
          override_input_cost_per_1m: input ?? null,
          override_output_cost_per_1m: output ?? null,
          effective_input_cost_per_1m: input ?? p.synced_input_cost_per_1m,
          effective_output_cost_per_1m: output ?? p.synced_output_cost_per_1m,
          has_override: (input ?? output ?? null) !== null,
        },
      };
      return new HttpResponse(null, { status: 204 });
    }),
  );
  return state;
}

async function openProviderModels(model: ProviderModel = GPT) {
  const user = userEvent.setup();
  renderWithProviders(
    <CatalogTab
      initialVirtualModels={[]}
      initialProviderModels={[model]}
      initialProviders={[PROVIDER]}
      syncSummary={SYNC}
      initialTab="provider"
    />,
  );
  const openDialog = async () => {
    await user.click(screen.getByLabelText('View pricing for gpt-5'));
    return within(await screen.findByRole('dialog'));
  };
  /** Opens another tab and comes back. */
  const comeBack = async () => {
    await user.click(screen.getByRole('tab', { name: /^Virtual models/ }));
    await user.click(screen.getByRole('tab', { name: /^Provider models/ }));
  };
  return { user, openDialog, comeBack };
}

const INPUT = 'Input, USD per 1M tokens';
const OUTPUT = 'Output, USD per 1M tokens';
const closed = () => waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());

describe('a changed provider model', () => {
  it('is still turned off after another tab was open', async () => {
    gateway();
    const { user, comeBack } = await openProviderModels();
    const toggle = () => screen.getByRole('switch', { name: 'Enable gpt-5' });
    await user.click(toggle());
    expect(toggle()).not.toBeChecked();
    await comeBack();
    expect(toggle()).not.toBeChecked();
  });

  it('has the same switch in its dialog', async () => {
    gateway();
    const { user, openDialog } = await openProviderModels();
    const dialog = await openDialog();
    await user.click(dialog.getByRole('switch', { name: 'Enable gpt-5' }));
    expect(dialog.getByRole('switch', { name: 'Enable gpt-5' })).not.toBeChecked();
  });

  it('goes back when the gateway refuses', async () => {
    gateway();
    server.use(
      http.put('/api/catalog/provider-models/azure/gpt-5', () =>
        HttpResponse.json({}, { status: 502 }),
      ),
    );
    const { user } = await openProviderModels();
    await user.click(screen.getByRole('switch', { name: 'Enable gpt-5' }));
    await waitFor(() => expect(screen.getByRole('switch', { name: 'Enable gpt-5' })).toBeChecked());
  });
});

describe('the own prices of a provider model', () => {
  it('loses the one whose field was emptied, and keeps the other', async () => {
    const sent = gateway();
    const { user, openDialog, comeBack } = await openProviderModels();
    const dialog = await openDialog();
    await user.clear(dialog.getByLabelText(INPUT));
    await user.click(dialog.getByRole('button', { name: 'Save price' }));
    await closed();
    expect(sent.bodies).toEqual([{ input_cost_per_1m: null, output_cost_per_1m: 10 }]);
    // The synced input price applies again.
    expect(screen.getByText('$1.50')).toBeInTheDocument();
    expect(screen.getByText('$10.00')).toBeInTheDocument();
    await comeBack();
    expect(screen.getByText('$1.50')).toBeInTheDocument();
    expect((await openDialog()).getByLabelText(INPUT)).toHaveValue(null);
  });

  it('loses both when both fields were emptied', async () => {
    const sent = gateway();
    const { user, openDialog } = await openProviderModels();
    const dialog = await openDialog();
    await user.clear(dialog.getByLabelText(INPUT));
    await user.clear(dialog.getByLabelText(OUTPUT));
    await user.click(dialog.getByRole('button', { name: 'Save price' }));
    await closed();
    expect(sent.bodies).toEqual([{ input_cost_per_1m: null, output_cost_per_1m: null }]);
    expect(screen.getByText('$12.00')).toBeInTheDocument();
    expect(
      (await openDialog()).queryByRole('button', { name: 'Use the synced price' }),
    ).not.toBeInTheDocument();
  });

  it('keeps the dialog open and says why when the gateway needs both prices', async () => {
    gateway().refuse = 'both prices are needed';
    const { user, openDialog } = await openProviderModels();
    const dialog = await openDialog();
    await user.clear(dialog.getByLabelText(INPUT));
    await user.click(dialog.getByRole('button', { name: 'Save price' }));
    expect(await dialog.findByText('both prices are needed')).toBeInTheDocument();
    expect(screen.getByText('$1.25')).toBeInTheDocument();
  });

  it('does not send a field that was empty before', async () => {
    const p = GPT.pricing!;
    const synced = {
      ...GPT,
      pricing: {
        ...p,
        override_input_cost_per_1m: null,
        override_output_cost_per_1m: null,
        has_override: false,
      },
    };
    const sent = gateway(synced);
    const { user, openDialog } = await openProviderModels(synced);
    const dialog = await openDialog();
    await user.click(dialog.getByRole('button', { name: 'Save price' }));
    expect(dialog.getByText('Enter an input or an output price.')).toBeInTheDocument();
    await user.type(dialog.getByLabelText(OUTPUT), '20');
    await user.click(dialog.getByRole('button', { name: 'Save price' }));
    await closed();
    expect(sent.bodies).toEqual([{ output_cost_per_1m: 20 }]);
  });
});
