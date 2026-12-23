/** Integration tests for the virtual models table and its phone rows. */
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

describe('the price column', () => {
  const view = (pricing: VirtualModel['pricing']) =>
    renderWithProviders(<VirtualModelsSection models={[vm({ pricing })]} onSelect={noop} />);

  it('says Unknown when the price is not known', () => {
    view(undefined);
    expect(screen.getByText('Unknown')).toBeInTheDocument();
  });

  it('writes input then output, under a header that names the unit', () => {
    view({ effective_input_cost_per_1m: 3, effective_output_cost_per_1m: 15 });
    expect(screen.getByText('$3.00')).toBeInTheDocument();
    expect(screen.getByText('$15.00')).toBeInTheDocument();
    expect(screen.getByRole('columnheader', { name: /Price per 1M tokens/ })).toBeInTheDocument();
  });

  it('names the unit of a model that is not billed by tokens, and no price', () => {
    view({ non_token_only: true, second_output_cost: 0.002 });
    expect(screen.getByText('By second')).toBeInTheDocument();
    expect(screen.queryByText(/\$\d/)).not.toBeInTheDocument();
  });
});

const route = (priority: number, modelId: string, enabled = true) => ({
  id: `r${priority}`,
  provider: 'bedrock' as const,
  modelId,
  priority,
  weight: 100,
  enabled,
});

describe('a row', () => {
  it('names the first two provider models in the order they are tried', () => {
    renderWithProviders(
      <VirtualModelsSection
        models={[vm({ routes: [route(3, 'third'), route(1, 'first'), route(2, 'second', false)] })]}
        onSelect={noop}
      />,
    );
    expect(screen.getByText('AWS Bedrock, first')).toBeInTheDocument();
    expect(screen.getByText('AWS Bedrock, second (off)')).toBeInTheDocument();
    expect(screen.queryByText(/third/)).not.toBeInTheDocument();
    expect(screen.getByText('+1 more')).toBeInTheDocument();
  });

  it('says a status only for a disabled model', () => {
    renderWithProviders(
      <VirtualModelsSection
        models={[vm(), vm({ id: 'vm-2', name: 'other', displayName: 'Other', enabled: false })]}
        onSelect={noop}
      />,
    );
    const rows = screen.getAllByRole('row').slice(1);
    const rowOf = (name: string) => rows.find((r) => r.textContent?.includes(name))!;
    expect(within(rowOf('Other')).getByText('Disabled')).toBeInTheDocument();
    expect(rowOf('Claude Sonnet 4.6').textContent).not.toMatch(/Enabled|Disabled/);
  });

  it('marks a declared virtual model', () => {
    renderWithProviders(<VirtualModelsSection models={[vm({ declared: true })]} onSelect={noop} />);
    expect(screen.getByText('Managed in git')).toBeInTheDocument();
  });
});

describe('on a phone', () => {
  beforeEach(() => stubViewport(false));

  it('lists virtual models as rows with price, strategy and route count', async () => {
    const onSelect = vi.fn();
    const { default: userEvent } = await import('@testing-library/user-event');
    renderWithProviders(
      <VirtualModelsSection
        models={[
          vm({
            strategy: 'weighted',
            pricing: { effective_input_cost_per_1m: 3, effective_output_cost_per_1m: 15 },
            routes: [route(1, 'm')],
          }),
        ]}
        onSelect={onSelect}
      />,
    );
    expect(screen.queryByRole('table')).not.toBeInTheDocument();
    expect(screen.getByText('anthropic/claude-sonnet-4-6')).toBeInTheDocument();
    expect(screen.getByText('Weighted split')).toBeInTheDocument();
    expect(screen.getByText('$3.00 in, $15.00 out')).toBeInTheDocument();
    await userEvent.click(
      screen.getByRole('button', {
        name: 'Open virtual model anthropic/claude-sonnet-4-6',
      }),
    );
    expect(onSelect).toHaveBeenCalledWith(expect.objectContaining({ id: 'vm-1' }));
  });
});
