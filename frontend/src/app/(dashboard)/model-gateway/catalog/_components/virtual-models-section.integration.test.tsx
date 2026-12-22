/**
 * Integration tests for pricing-related cells in the virtual-models table.
 *
 * VmEffectivePriceCell is private, so we drive it through the exported
 * VirtualModelsSection and assert on the rendered text / indicators.
 */
import { describe, it, expect, vi, afterEach, beforeEach } from 'vitest';
import { screen, within } from '@testing-library/react';
import { renderWithProviders } from '@keelgate/test-utils';
import { VirtualModelsSection } from './virtual-models-section';
import type { VirtualModel } from '../_types/catalog';
import { stubViewport } from '../../_components/set-viewport';

// The tables are the wide layout; a narrow viewport swaps them for cards (see the narrow suites).
beforeEach(() => stubViewport(true));
afterEach(() => vi.restoreAllMocks());

function vm(overrides: Partial<VirtualModel> = {}): VirtualModel {
  return {
    id: 'vm-1',
    family: 'anthropic',
    name: 'claude-sonnet-4-6',
    displayName: 'Claude Sonnet 4.6',
    description: '',
    strategy: 'priority',
    routes: [],
    enabled: true,
    declared: false,
    ...overrides,
  };
}

const noop = vi.fn();

describe('VmEffectivePriceCell', () => {
  it('renders Unknown state when pricing is absent', () => {
    renderWithProviders(
      <VirtualModelsSection models={[vm({ pricing: undefined })]} onSelect={noop} />,
    );
    expect(screen.getByText('Unknown')).toBeInTheDocument();
  });

  it('renders token pricing when effective token costs are non-zero', () => {
    renderWithProviders(
      <VirtualModelsSection
        models={[
          vm({
            pricing: {
              effective_input_cost_per_1m: 3.0,
              effective_output_cost_per_1m: 15.0,
            },
          }),
        ]}
        onSelect={noop}
      />,
    );
    // fmtCost(3.0)/1M — the cell renders "X/1M" for the input price
    const cells = screen.getAllByText((_, el) => el?.textContent?.includes('/1M') ?? false);
    expect(cells.length).toBeGreaterThan(0);
  });

  it('renders info icon (no price text) when non_token_only is true', () => {
    renderWithProviders(
      <VirtualModelsSection
        models={[
          vm({
            pricing: {
              non_token_only: true,
            },
          }),
        ]}
        onSelect={noop}
      />,
    );
    // No price text and no em-dash — the cell renders only a muted info icon.
    expect(screen.queryByText('—')).not.toBeInTheDocument();
    expect(screen.queryByText(/\$\d/)).not.toBeInTheDocument();
    expect(screen.queryByText('Unknown')).not.toBeInTheDocument();
  });
});

describe('VmEffectivePriceCell tooltip', () => {
  it('opens on hover', async () => {
    const { default: userEvent } = await import('@testing-library/user-event');
    renderWithProviders(
      <VirtualModelsSection models={[vm({ pricing: { non_token_only: true } })]} onSelect={noop} />,
    );
    await userEvent.setup().hover(screen.getByRole('button', { name: /non-token pricing/i }));
    expect((await screen.findAllByText(/non-token pricing/i)).length).toBeGreaterThan(0);
  });

  // The virtual model editor has no pricing detail view at all — "see model
  // details" here points nowhere real, unlike the same copy on the provider
  // catalog page, which does open a detail overlay with the actual dimensions.
  it('does not promise a model-details view the VM editor does not have', async () => {
    const { default: userEvent } = await import('@testing-library/user-event');
    renderWithProviders(
      <VirtualModelsSection models={[vm({ pricing: { non_token_only: true } })]} onSelect={noop} />,
    );
    await userEvent.setup().hover(screen.getByRole('button', { name: /non-token pricing/i }));
    expect(screen.queryByText(/see model details/i)).not.toBeInTheDocument();
  });
});

describe('managed in git', () => {
  it('marks a declared virtual model', () => {
    renderWithProviders(<VirtualModelsSection models={[vm({ declared: true })]} onSelect={noop} />);
    expect(screen.getByText('Managed in git')).toBeInTheDocument();
  });

  it('offers no create control with the platform switch off', () => {
    renderWithProviders(
      <VirtualModelsSection models={[vm()]} onSelect={noop} apiAuthoring={false} />,
    );
    expect(screen.queryByRole('button', { name: /new virtual model/i })).not.toBeInTheDocument();
  });
});

describe('on a phone', () => {
  beforeEach(() => stubViewport(false));

  it('lists virtual models as cards with strategy, price and routes', () => {
    renderWithProviders(
      <VirtualModelsSection
        models={[
          vm({
            strategy: 'weighted',
            pricing: { effective_input_cost_per_1m: 3, effective_output_cost_per_1m: 15 },
            routes: [
              {
                id: 'r1',
                provider: 'bedrock:aus',
                modelId: 'm',
                priority: 1,
                weight: 100,
                inputCostPer1M: 0,
                outputCostPer1M: 0,
                enabled: true,
              },
            ],
          }),
        ]}
        onSelect={noop}
      />,
    );
    expect(screen.queryByRole('table')).not.toBeInTheDocument();
    expect(screen.getByText('anthropic/claude-sonnet-4-6')).toBeInTheDocument();
    expect(screen.getByText('Weighted Split')).toBeInTheDocument();
    expect(screen.getByText('$3.0000 in · $15.0000 out /1M')).toBeInTheDocument();
    const card = screen.getByRole('button', {
      name: 'Open virtual model anthropic/claude-sonnet-4-6',
    });
    expect(within(card).getByText('Enabled')).toBeInTheDocument();
  });

  it('opens the editor from a card and from the new-model button', async () => {
    const onSelect = vi.fn();
    renderWithProviders(<VirtualModelsSection models={[vm()]} onSelect={onSelect} />);
    const { default: userEvent } = await import('@testing-library/user-event');
    await userEvent.click(
      screen.getByRole('button', { name: 'Open virtual model anthropic/claude-sonnet-4-6' }),
    );
    expect(onSelect).toHaveBeenCalledWith(expect.objectContaining({ id: 'vm-1' }));
    await userEvent.click(screen.getByRole('button', { name: /new virtual model/i }));
    expect(onSelect).toHaveBeenLastCalledWith(expect.objectContaining({ id: '__new__' }));
  });

  it('marks a declared model and still offers no create control with the switch off', () => {
    renderWithProviders(
      <VirtualModelsSection
        models={[vm({ declared: true })]}
        onSelect={noop}
        apiAuthoring={false}
      />,
    );
    expect(screen.getByText('Managed in git')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /new virtual model/i })).not.toBeInTheDocument();
  });
});
