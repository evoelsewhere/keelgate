import { describe, it, expect, vi, afterEach, beforeEach } from 'vitest';
import { screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { renderWithProviders } from '@keelgate/test-utils';
import { RoutesTab } from './routes-tab';
import type { ProviderModel, RouteTarget, VirtualModel } from '../_types/catalog';
import { stubViewport } from '../../_components/set-viewport';

// The tables are the wide layout; a narrow viewport swaps them for cards (see the narrow suites).
beforeEach(() => stubViewport(true));
afterEach(() => vi.restoreAllMocks());

function route(overrides: Partial<RouteTarget> = {}): RouteTarget {
  return {
    id: 'r1',
    provider: 'compatible:openrouter',
    modelId: 'openai/gpt-oss-20b',
    priority: 1,
    weight: 0,
    enabled: true,
    ...overrides,
  };
}

function virtualModel(routes: RouteTarget[]): VirtualModel {
  return { routes, strategy: 'priority' } as unknown as VirtualModel;
}

const discovered: ProviderModel[] = [
  {
    provider: 'compatible:openrouter',
    modelId: 'openai/gpt-oss-20b',
    displayName: 'openai/gpt-oss-20b',
    family: 'openai',
    capabilities: ['chat'],
    aliases: [],
    inputModalities: ['text'],
    outputModalities: ['text'],
    dialects: ['openai'],
    enabled: true,
  },
];

describe('RoutesTab', () => {
  it('offers only the registered providers', () => {
    renderWithProviders(
      <RoutesTab
        model={virtualModel([route()])}
        onChange={vi.fn()}
        providerModels={discovered}
        providers={['bedrock:us', 'compatible:openrouter']}
      />,
    );
    const options = within(screen.getAllByRole('combobox')[0])
      .getAllByRole('option')
      .map((o) => o.getAttribute('value'));
    expect(options).toEqual(['bedrock:us', 'compatible:openrouter']);
  });

  it('keeps an unregistered provider selectable on an existing route', () => {
    renderWithProviders(
      <RoutesTab
        model={virtualModel([route({ provider: 'compatible:gone', modelId: 'm' })])}
        onChange={vi.fn()}
        providerModels={[]}
        providers={['compatible:openrouter']}
      />,
    );
    const options = within(screen.getAllByRole('combobox')[0])
      .getAllByRole('option')
      .map((o) => o.getAttribute('value'));
    expect(options).toEqual(['compatible:gone', 'compatible:openrouter']);
  });

  it('adds a route on the first registered provider', async () => {
    const onChange = vi.fn();
    renderWithProviders(
      <RoutesTab
        model={virtualModel([])}
        onChange={onChange}
        providerModels={discovered}
        providers={['compatible:openrouter']}
      />,
    );
    await userEvent.click(screen.getByRole('button', { name: /Add route/ }));
    expect(onChange.mock.calls[0][0].routes[0].provider).toBe('compatible:openrouter');
  });

  it('shows an empty state and disables adding a route with no providers', () => {
    renderWithProviders(
      <RoutesTab model={virtualModel([])} onChange={vi.fn()} providerModels={[]} providers={[]} />,
    );
    expect(screen.getByText(/No providers are registered/)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /Add route/ })).toBeDisabled();
  });

  it('names each route toggle by its position', () => {
    renderWithProviders(
      <RoutesTab
        model={virtualModel([route({ id: 'r1' }), route({ id: 'r2', priority: 2 })])}
        onChange={vi.fn()}
        providerModels={discovered}
        providers={['compatible:openrouter']}
      />,
    );
    expect(screen.getByRole('switch', { name: 'Enable route 1' })).toBeInTheDocument();
    expect(screen.getByRole('switch', { name: 'Enable route 2' })).toBeInTheDocument();
  });
});

describe('a route price', () => {
  const view = (pricing?: ProviderModel['pricing']) =>
    renderWithProviders(
      <RoutesTab
        model={virtualModel([route()])}
        onChange={vi.fn()}
        providerModels={[{ ...discovered[0]!, pricing }]}
        providers={['compatible:openrouter']}
      />,
    );

  it('is one line under the model, not a field', () => {
    view({
      effective_input_cost_per_1m: 1,
      effective_output_cost_per_1m: 5,
    } as ProviderModel['pricing']);
    expect(screen.getByText('$1.00 in, $5.00 out per 1M tokens')).toBeInTheDocument();
    expect(screen.queryByText('Input /1M')).not.toBeInTheDocument();
  });

  it('says when no price is known', () => {
    view();
    expect(screen.getByText('No price known')).toBeInTheDocument();
  });
});
