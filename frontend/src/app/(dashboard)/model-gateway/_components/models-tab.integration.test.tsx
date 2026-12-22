/**
 * Integration tests for the Models tab: prices, copying an id, status, the filters, the phone rows
 * and the model dialog.
 */
import { describe, it, expect, afterEach, beforeEach, vi } from 'vitest';
import { screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { renderWithProviders } from '@keelgate/test-utils';
import { ModelsTab } from './models-tab';
import { ModelsProvider } from '../_context/models-context';
import type { ModelRow, ModelObjectPricing } from '../_types';
import { stubViewport } from './set-viewport';

// The tables are the wide layout; a narrow viewport swaps them for cards (see the narrow suites).
beforeEach(() => stubViewport(true));
afterEach(() => vi.restoreAllMocks());

function row(
  id: string,
  pricing?: ModelObjectPricing,
  extra: Partial<Pick<ModelRow, 'capabilities' | 'status'>> = {},
): ModelRow {
  return {
    id,
    name: id,
    owned_by: 'bedrock',
    family: 'anthropic',
    aliases: [],
    input_modalities: ['text'],
    output_modalities: ['text'],
    dialects: ['openai'],
    capabilities: [],
    status: 'available',
    pricing,
    favourite: false,
    ...extra,
  };
}

function renderTab(rows: ModelRow[]) {
  return renderWithProviders(
    <ModelsProvider initialData={rows} initialError={null}>
      <ModelsTab />
    </ModelsProvider>,
  );
}

/** Replaces the clipboard userEvent installs, and records what was written. */
function clipboard() {
  const written: string[] = [];
  vi.spyOn(navigator.clipboard, 'writeText').mockImplementation(async (text) => {
    written.push(text);
  });
  return written;
}

const priced = (input: number, output: number) => ({
  effective_input_cost_per_1m: input,
  effective_output_cost_per_1m: output,
});

describe('price column', () => {
  it('writes input then output, with enough decimals to tell cheap models apart', () => {
    renderTab([row('cheap', priced(0.0375, 0.15)), row('dear', priced(15, 75))]);
    for (const price of ['$0.0375', '$0.15', '$15.00', '$75.00']) {
      expect(screen.getByText(price)).toBeInTheDocument();
    }
    expect(screen.getByRole('columnheader', { name: /Price per 1M tokens/ })).toBeInTheDocument();
  });

  it('says Unknown, never zero, and names the unit of a model not billed by tokens', () => {
    renderTab([
      row('no-pricing'),
      row('image', { non_token_only: true, image_input_cost: 0.0001 }),
    ]);
    expect(screen.getByText('Unknown')).toBeInTheDocument();
    expect(screen.getByText('By image')).toBeInTheDocument();
    expect(screen.queryByText('$0.00')).not.toBeInTheDocument();
  });

  it('keeps the models without a token price together when sorting by price', async () => {
    const user = userEvent.setup();
    renderTab([
      row('cheap', priced(1, 1)),
      row('nontoken-a', { non_token_only: true, image_input_cost: 0.0001 }),
      row('dear', priced(50, 100)),
      row('nontoken-b', { non_token_only: true, second_input_cost: 0.002 }),
    ]);
    await user.click(screen.getByRole('button', { name: 'Sort by Price per 1M tokens' }));
    const order = screen
      .getAllByRole('row')
      .slice(1)
      .map((r) => r.textContent ?? '');
    const a = order.findIndex((t) => t.includes('nontoken-a'));
    const b = order.findIndex((t) => t.includes('nontoken-b'));
    expect(Math.abs(a - b)).toBe(1);
  });
});

describe('a row', () => {
  it('copies the full id without opening the dialog', async () => {
    const user = userEvent.setup();
    const written = clipboard();
    renderTab([row('anthropic/claude-a')]);
    await user.click(screen.getByRole('button', { name: 'Copy anthropic/claude-a' }));
    expect(written).toEqual(['anthropic/claude-a']);
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
  });

  it('names a status only for a model that cannot be called', () => {
    renderTab([row('up'), row('down', undefined, { status: 'unavailable' })]);
    const rows = screen.getAllByRole('row').slice(1);
    const rowOf = (id: string) => rows.find((r) => r.textContent?.includes(id))!;
    expect(within(rowOf('down')).getByText('Unavailable')).toBeInTheDocument();
    expect(rowOf('up').textContent).not.toMatch(/available/i);
  });

  it('offers the Unavailable filter only when a model is unavailable', () => {
    renderTab([row('up')]);
    expect(screen.queryByRole('button', { name: /^Unavailable/ })).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: /^All/ })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /^Favourites/ })).toBeInTheDocument();
  });

  it('keeps only the favourites under that filter', async () => {
    const user = userEvent.setup();
    renderTab([row('alpha'), row('beta')]);
    await user.click(screen.getAllByRole('button', { name: 'Add to favourites' })[0]!);
    await user.click(screen.getByRole('button', { name: /^Favourites/ }));
    expect(screen.getAllByRole('row')).toHaveLength(2);
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
  });
});

describe('the model dialog', () => {
  it('shows the facts, copies the id and leads to Setup', async () => {
    const user = userEvent.setup();
    const written = clipboard();
    renderTab([row('alpha', priced(3, 15), { capabilities: ['chat', 'embedding'] })]);
    await user.click(screen.getByRole('row', { name: 'View details for alpha' }));
    const dialog = await screen.findByRole('dialog');
    expect(within(dialog).getByText('chat, embedding')).toBeInTheDocument();
    expect(within(dialog).getByText('Available')).toBeInTheDocument();
    expect(within(dialog).getByRole('link', { name: 'Set up a tool' })).toHaveAttribute(
      'href',
      '/model-gateway/setup',
    );
    await user.click(within(dialog).getByRole('button', { name: 'Copy Model ID' }));
    expect(written).toEqual(['alpha']);
  });
});

describe('states', () => {
  it('says there are no models yet', () => {
    renderTab([]);
    expect(screen.getByText('No models yet')).toBeInTheDocument();
  });

  it('says the models did not load, and offers to try again', () => {
    renderWithProviders(
      <ModelsProvider initialData={[]} initialError="503">
        <ModelsTab />
      </ModelsProvider>,
    );
    expect(screen.getByText('Models did not load')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Try again' })).toBeInTheDocument();
  });
});

describe('Capability filter', () => {
  const rows = [
    row('chat-up', undefined, { capabilities: ['chat'] }),
    row('chat-down', undefined, { capabilities: ['chat'], status: 'unavailable' }),
    row('embed-up', undefined, { capabilities: ['embedding'] }),
    row('multi-up', undefined, { capabilities: ['chat', 'embedding'] }),
    row('image-up', undefined, { capabilities: ['image'] }),
  ];

  function visibleIds(): string[] {
    return screen
      .getAllByRole('row')
      .slice(1)
      .map((r) => rows.find((m) => r.textContent?.includes(m.id))?.id ?? '')
      .sort();
  }

  // Header filter buttons are all named "Filter"; "Can do" holds the first.
  async function openCapabilityFilter(user: ReturnType<typeof userEvent.setup>) {
    await user.click(screen.getAllByRole('button', { name: 'Filter' })[0]!);
    return within(screen.getByRole('group', { name: 'Filter options' }));
  }

  it('offers only the capabilities present in the loaded models', async () => {
    const user = userEvent.setup();
    renderTab(rows);
    const options = await openCapabilityFilter(user);
    expect(options.getAllByRole('button').map((b) => b.textContent)).toEqual([
      'chat',
      'embedding',
      'image',
    ]);
  });

  it('narrows the rows to the selected capability', async () => {
    const user = userEvent.setup();
    renderTab(rows);
    const options = await openCapabilityFilter(user);
    await user.click(options.getByRole('button', { name: 'embedding' }));
    expect(visibleIds()).toEqual(['embed-up', 'multi-up']);
  });

  it('keeps models matching any of several selected capabilities', async () => {
    const user = userEvent.setup();
    renderTab(rows);
    const options = await openCapabilityFilter(user);
    await user.click(options.getByRole('button', { name: 'embedding' }));
    await user.click(options.getByRole('button', { name: 'image' }));
    expect(visibleIds()).toEqual(['embed-up', 'image-up', 'multi-up']);
  });

  it('restores every row when the filter is cleared', async () => {
    const user = userEvent.setup();
    renderTab(rows);
    const options = await openCapabilityFilter(user);
    await user.click(options.getByRole('button', { name: 'image' }));
    expect(visibleIds()).toEqual(['image-up']);
    await user.click(screen.getByRole('button', { name: /Clear filter/ }));
    expect(visibleIds()).toEqual(['chat-down', 'chat-up', 'embed-up', 'image-up', 'multi-up']);
  });

  it('combines with the unavailable quick filter', async () => {
    const user = userEvent.setup();
    renderTab(rows);
    const options = await openCapabilityFilter(user);
    await user.click(options.getByRole('button', { name: 'chat' }));
    expect(visibleIds()).toEqual(['chat-down', 'chat-up', 'multi-up']);

    await user.keyboard('{Escape}');
    await user.click(screen.getByRole('button', { name: /^Unavailable/ }));
    expect(visibleIds()).toEqual(['chat-down']);
  });
});

describe('on a phone', () => {
  beforeEach(() => stubViewport(false));

  it('lists the models as rows, with the price and what each can do', () => {
    renderTab([
      row('token', priced(3, 15), { capabilities: ['chat'] }),
      row('image', { non_token_only: true, image_input_cost: 0.0001 }),
    ]);
    expect(screen.queryByRole('table')).not.toBeInTheDocument();
    expect(screen.getByText('$3.00 in, $15.00 out')).toBeInTheDocument();
    expect(screen.getByText('By image')).toBeInTheDocument();
    expect(screen.getByText('chat')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'View details for token' })).toBeInTheDocument();
  });

  it('copies and pins from the row without opening it', async () => {
    const user = userEvent.setup();
    const written = clipboard();
    renderTab([row('alpha')]);
    await user.click(screen.getByRole('button', { name: 'Copy alpha' }));
    await user.click(screen.getByRole('button', { name: 'Add to favourites' }));
    expect(written).toEqual(['alpha']);
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'View details for alpha' }));
    expect(await screen.findByRole('dialog')).toBeInTheDocument();
  });
});
