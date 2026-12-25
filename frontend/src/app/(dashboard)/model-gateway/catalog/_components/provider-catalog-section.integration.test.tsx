/**
 * Integration tests for pricing cells in the provider-catalog table.
 *
 * EffectivePriceCell and NonTokenPricingRows are private, so we drive them
 * through the exported ProviderCatalogSection with controlled props.
 */
import { describe, it, expect, afterEach, beforeEach, vi } from 'vitest';
import { screen, fireEvent, waitFor } from '@testing-library/react';
import { renderWithProviders } from '@keelgate/test-utils';
import { ProviderCatalogSection } from './provider-catalog-section';
import type { ProviderModel } from '../_types/catalog';
import type { PricingEntry } from '../_types/catalog';
import { stubViewport } from '../../_components/set-viewport';

// The tables are the wide layout; a narrow viewport swaps them for cards (see the narrow suites).
beforeEach(() => stubViewport(true));
afterEach(() => vi.restoreAllMocks());

function pricing(overrides: Partial<PricingEntry> = {}): PricingEntry {
  return {
    provider: 'bedrock',
    model_id: 'test-model',
    synced_input_cost_per_1m: 0,
    synced_output_cost_per_1m: 0,
    synced_cache_read_cost_per_1m: 0,
    synced_cache_write_cost_per_1m: 0,
    override_input_cost_per_1m: null,
    override_output_cost_per_1m: null,
    override_cache_read_cost_per_1m: null,
    override_cache_write_cost_per_1m: null,
    effective_input_cost_per_1m: 0,
    effective_output_cost_per_1m: 0,
    has_override: false,
    last_synced_at: '2026-07-01T00:00:00Z',
    ...overrides,
  };
}

const Section = ({ models }: { models: ProviderModel[] }) => (
  <ProviderCatalogSection models={models} onChange={vi.fn()} onPriced={vi.fn()} />
);

function model(overrides: Partial<ProviderModel> = {}): ProviderModel {
  return {
    provider: 'bedrock',
    modelId: 'test-model',
    displayName: 'Test Model',
    family: 'anthropic',
    capabilities: ['chat'],
    aliases: [],
    inputModalities: ['text'],
    outputModalities: ['text'],
    dialects: ['openai'],
    enabled: true,
    ...overrides,
  };
}

describe('EffectivePriceCell (provider catalog)', () => {
  it('renders Unknown when model has no pricing', () => {
    renderWithProviders(<Section models={[model({ pricing: undefined })]} />);
    expect(screen.getByText('Unknown')).toBeInTheDocument();
  });

  it('renders token pricing when effective costs are non-zero', () => {
    renderWithProviders(
      <Section
        models={[
          model({
            pricing: pricing({
              effective_input_cost_per_1m: 3.0,
              effective_output_cost_per_1m: 15.0,
            }),
          }),
        ]}
      />,
    );
    expect(screen.getByText('$3.00')).toBeInTheDocument();
    expect(screen.getByText('$15.00')).toBeInTheDocument();
  });

  it('renders info icon (no price text) when token costs are zero (non-token-only model)', () => {
    renderWithProviders(
      <Section
        models={[
          model({
            pricing: pricing({
              effective_input_cost_per_1m: 0,
              effective_output_cost_per_1m: 0,
              synced_image_input_cost_per_image: 0.001,
            }),
          }),
        ]}
      />,
    );
    // No em-dash and no dollar price — just a muted info icon.
    expect(screen.queryByText('—')).not.toBeInTheDocument();
    expect(screen.queryByText(/\$\d/)).not.toBeInTheDocument();
  });
});

describe('NonTokenPricingRows', () => {
  it('renders image input row when synced_image_input_cost_per_image is set', async () => {
    renderWithProviders(
      <Section
        models={[
          model({
            pricing: pricing({
              synced_image_input_cost_per_image: 0.001,
            }),
          }),
        ]}
      />,
    );
    // Open the detail overlay by clicking the row.
    fireEvent.click(screen.getByText('test-model'));
    expect(await screen.findByText('$0.001 per image in')).toBeInTheDocument();
  });

  it('renders audio pricing rows when audio costs are set', async () => {
    renderWithProviders(
      <Section
        models={[
          model({
            pricing: pricing({
              synced_audio_input_cost_per_1m: 1.5,
              synced_audio_output_cost_per_1m: 3.0,
            }),
          }),
        ]}
      />,
    );
    // Open the detail overlay by clicking the row.
    fireEvent.click(screen.getByText('test-model'));
    expect(await screen.findByText('$1.50 per 1M audio tokens in')).toBeInTheDocument();
    expect(await screen.findByText('$3.00 per 1M audio tokens out')).toBeInTheDocument();
  });
});

describe('EffectivePriceCell tooltip (provider catalog)', () => {
  it('names the unit of a model that is not billed by tokens', () => {
    renderWithProviders(
      <Section
        models={[model({ pricing: pricing({ synced_image_input_cost_per_image: 0.001 }) })]}
      />,
    );
    expect(screen.getByText('By image')).toBeInTheDocument();
    expect(screen.queryByText('$0.00')).not.toBeInTheDocument();
  });
});

describe('Detail overlay token rows', () => {
  // A non-token-only model has no legitimate token price. Showing "$0.00" rows
  // next to the real image/audio rows reads as free, which it is not.
  it('omits the synced token rows for a non-token-only model', async () => {
    renderWithProviders(
      <Section
        models={[model({ pricing: pricing({ synced_image_input_cost_per_image: 0.001 }) })]}
      />,
    );
    fireEvent.click(screen.getByText('test-model'));
    expect(await screen.findByText('$0.001 per image in')).toBeInTheDocument();
    expect(screen.queryByText(/ (in|out) per 1M tokens$/)).not.toBeInTheDocument();
  });

  it('keeps the synced token rows for a token-priced model', async () => {
    renderWithProviders(
      <Section
        models={[
          model({
            pricing: pricing({
              synced_input_cost_per_1m: 3,
              synced_output_cost_per_1m: 15,
              effective_input_cost_per_1m: 3,
              effective_output_cost_per_1m: 15,
            }),
          }),
        ]}
      />,
    );
    fireEvent.click(screen.getByText('test-model'));
    expect(await screen.findByText('$3.00 in per 1M tokens')).toBeInTheDocument();
    expect(await screen.findByText('$15.00 out per 1M tokens')).toBeInTheDocument();
  });

  // Image costs are a dollar-per-image figure with no other cue to that unit;
  // unlike the audio rows there is no "/1M" in the label.
  it('labels image dimensions with the per-image unit', async () => {
    renderWithProviders(
      <Section
        models={[
          model({
            pricing: pricing({
              synced_image_input_cost_per_image: 0.001,
              synced_image_output_cost_per_image: 0.002,
            }),
          }),
        ]}
      />,
    );
    fireEvent.click(screen.getByText('test-model'));
    expect(await screen.findByText('$0.001 per image in')).toBeInTheDocument();
    expect(await screen.findByText('$0.002 per image out')).toBeInTheDocument();
  });
});

describe('Enabled toggles', () => {
  it('names the table and detail toggles after the model', async () => {
    renderWithProviders(<Section models={[model()]} />);
    expect(screen.getByRole('switch', { name: 'Enable test-model' })).toBeInTheDocument();
    fireEvent.click(screen.getByText('test-model'));
    await waitFor(() =>
      expect(
        screen.getAllByRole('switch', { name: 'Enable test-model', hidden: true }),
      ).toHaveLength(2),
    );
  });
});

describe('on a phone', () => {
  beforeEach(() => stubViewport(false));

  it('lists provider models as cards, the display name first and the model ID under it', () => {
    renderWithProviders(
      <Section
        models={[
          model({
            pricing: pricing({
              effective_input_cost_per_1m: 3,
              effective_output_cost_per_1m: 15,
            }),
          }),
        ]}
      />,
    );
    expect(screen.queryByRole('table')).not.toBeInTheDocument();
    expect(screen.getByText('Test Model')).toBeInTheDocument();
    expect(screen.getByText('test-model')).toBeInTheDocument();
    expect(screen.getByText('$3.00 in, $15.00 out')).toBeInTheDocument();
    expect(screen.getByText('AWS Bedrock')).toBeInTheDocument();
  });

  it('opens the pricing dialog from a card without toggling the model', async () => {
    renderWithProviders(<Section models={[model({ pricing: pricing() })]} />);
    fireEvent.click(screen.getByRole('button', { name: 'View pricing for test-model' }));
    expect(await screen.findByText('Price set by an admin')).toBeInTheDocument();
  });

  it('keeps the enabled switch on the card, named after the model', () => {
    renderWithProviders(<Section models={[model()]} />);
    expect(screen.getByRole('switch', { name: 'Enable test-model' })).toBeInTheDocument();
  });

  it('pages a long catalog instead of rendering every card', () => {
    const many = Array.from({ length: 45 }, (_, i) =>
      model({ modelId: `model-${i}`, displayName: '' }),
    );
    renderWithProviders(<Section models={many} />);
    expect(screen.getAllByRole('button', { name: /^View pricing for / })).toHaveLength(20);
    expect(screen.getByRole('button', { name: /Show 20 more \(25 left\)/ })).toBeInTheDocument();
  });
});

describe('the limits of a model', () => {
  const open = (overrides: Partial<ProviderModel>, onChange = vi.fn()) => {
    renderWithProviders(
      <ProviderCatalogSection
        models={[model({ provider: 'compatible:a', contextWindow: 200000, ...overrides })]}
        onChange={onChange}
        onPriced={vi.fn()}
      />,
    );
    fireEvent.click(screen.getByText('Test Model'));
    return onChange;
  };
  const type = (label: string, value: string) =>
    fireEvent.change(screen.getByLabelText(label), { target: { value } });

  it('shows the known limit, saves what is typed and clears what is emptied', async () => {
    const fetchSpy = vi
      .spyOn(global, 'fetch')
      .mockImplementation(async () => new Response(null, { status: 204 }));
    const onChange = open({ ownMaxOutputTokens: 9 });
    expect(screen.getByLabelText('Context window, tokens')).toHaveAttribute(
      'placeholder',
      '200000',
    );
    type('Context window, tokens', '64000');
    type('Longest answer, tokens', '');
    fireEvent.click(screen.getByRole('button', { name: 'Save limits' }));
    expect(await screen.findByText('Saved.')).toBeInTheDocument();
    const [url, init] = fetchSpy.mock.calls.at(-1)!;
    expect(url).toBe('/api/catalog/provider-models/compatible%3Aa/test-model');
    expect(JSON.parse(String(init?.body))).toEqual({
      context_window: 64000,
      max_output_tokens: null,
    });
    expect(onChange).toHaveBeenCalledWith('compatible:a', 'test-model', {
      override_context_window: 64000,
      override_max_output_tokens: undefined,
    });
  });

  it('refuses what is no whole number and says when saving failed', async () => {
    const fetchSpy = vi
      .spyOn(global, 'fetch')
      .mockImplementation(async () =>
        Response.json({ message: 'The gateway is busy.' }, { status: 502 }),
      );
    open({});
    for (const wrong of ['1.5', '-1', '0', 'many', '100000001']) {
      type('Context window, tokens', wrong);
      fireEvent.click(screen.getByRole('button', { name: 'Save limits' }));
      expect(screen.getByText(/Enter each limit as a whole number/)).toBeInTheDocument();
    }
    expect(fetchSpy).not.toHaveBeenCalled();
    type('Context window, tokens', '5');
    fireEvent.click(screen.getByRole('button', { name: 'Save limits' }));
    expect(await screen.findByText('The gateway is busy.')).toBeInTheDocument();
    expect(screen.queryByText('Saved.')).not.toBeInTheDocument();
  });
});
