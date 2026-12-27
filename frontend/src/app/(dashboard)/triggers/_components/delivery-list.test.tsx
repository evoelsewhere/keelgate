import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, screen, within } from '@testing-library/react';
import { renderWithProviders } from '@keelgate/test-utils';
import { DeliveryList } from './delivery-list';
import { makeDelivery } from '../_types/fixtures';
import { EMPTY_TRIGGER_STATS } from '../_types/stats';
import { mockViewport } from './viewport-test-support';

// The table is the desktop layout; the cards have their own describe at the end.
beforeEach(() => mockViewport(true));
afterEach(() => vi.restoreAllMocks());

const run = (status: string) => ({
  triggerId: 'trg-1',
  triggerName: 'gh-push',
  runId: null,
  status,
  error: null,
  createdAt: null,
});

const DELIVERIES = [
  makeDelivery({ id: 'd-ok', status: 'dispatched', runs: [run('dispatched')] }),
  makeDelivery({ id: 'd-bad', status: 'failed', runs: [run('failed')] }),
  makeDelivery({ id: 'd-skip', status: 'skipped', runs: [run('skipped')] }),
  makeDelivery({ id: 'd-old', status: 'dispatched', runs: [run('superseded')] }),
  makeDelivery({ id: 'd-dup', status: 'duplicate' }),
  makeDelivery({ id: 'd-miss', status: 'missed' }),
];

const STATS = {
  ...EMPTY_TRIGGER_STATS,
  deliveries: 12,
  statusCounts: { started: 4, failed: 2, filtered: 5, superseded: 1 },
};

function renderList(props: Partial<React.ComponentProps<typeof DeliveryList>> = {}) {
  const onToggleExpanded = vi.fn();
  renderWithProviders(
    <DeliveryList
      deliveries={DELIVERIES}
      filter="all"
      onFilterChange={vi.fn()}
      stats={STATS}
      window="24h"
      triggerId="trg-1"
      expandedId={null}
      onToggleExpanded={onToggleExpanded}
      {...props}
    />,
  );
  return { onToggleExpanded };
}

describe('DeliveryList', () => {
  it('shows a placeholder while the first page loads, and no table', () => {
    renderList({ loading: true });
    expect(screen.getByRole('status', { name: 'Loading deliveries' })).toBeInTheDocument();
    expect(screen.queryByRole('table')).toBeNull();
  });

  it('offers a retry when the first fetch fails', () => {
    const onRetry = vi.fn();
    renderList({ deliveries: [], error: 'boom', onRetry });
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
    expect(onRetry).toHaveBeenCalled();
  });

  it("shows the trigger's counts for the window, which add up to All, and asks for the chosen status", () => {
    const onFilterChange = vi.fn();
    renderList({ onFilterChange, window: '7d' });
    const group = screen.getByRole('group', { name: /Filter deliveries by outcome.*last 7d/ });
    const count = (name: RegExp) =>
      Number(within(group).getByRole('button', { name }).textContent?.replace(/\D/g, ''));
    expect(count(/All/)).toBe(12);
    expect(count(/Started/)).toBe(4);
    expect(count(/Filtered/)).toBe(5);
    // An outcome nothing had is not offered; All, Started and Failed always are.
    expect(within(group).queryByRole('button', { name: /Missed|Skipped|Verified/ })).toBeNull();
    const chips = [/Started/, /Failed/, /Filtered/, /Superseded/];
    expect(chips.reduce((sum, name) => sum + count(name), 0)).toBe(count(/All/));
    expect(screen.getByText('Last 7d')).toBeInTheDocument();
    fireEvent.click(within(group).getByRole('button', { name: /Filtered/ }));
    expect(onFilterChange).toHaveBeenCalledWith('filtered');
  });

  it('shows the chips without counts for all history', () => {
    renderList({ window: 'all' });
    const group = screen.getByRole('group', { name: 'Filter deliveries by outcome' });
    expect(within(group).getByRole('button', { name: 'Started' })).toHaveTextContent(/^Started$/);
    expect(screen.queryByText(/^Last /)).toBeNull();
  });

  it('keeps the filter on screen when a filtered page is empty', () => {
    renderList({ deliveries: [], filter: 'missed' });
    expect(screen.getByRole('group', { name: /Filter deliveries by outcome/ })).toBeInTheDocument();
    expect(screen.getByText('No missed deliveries in the last 24 hours')).toBeInTheDocument();
  });

  it('opens a row in place and reports it', () => {
    const { onToggleExpanded } = renderList();
    fireEvent.click(screen.getByRole('row', { name: 'Show payload for delivery d-bad' }));
    expect(onToggleExpanded).toHaveBeenCalledWith('d-bad');
  });

  it('closes the open row', () => {
    const { onToggleExpanded } = renderList({ expandedId: 'd-bad' });
    fireEvent.click(screen.getByRole('row', { name: 'Show payload for delivery d-bad' }));
    expect(onToggleExpanded).toHaveBeenCalledWith(null);
  });

  it('pages past the loaded rows from the server with the one pager, counting N+ until the end', () => {
    const onLoadOlder = vi.fn();
    renderList({ hasMore: true, onLoadOlder });
    expect(screen.getByText(/of 6\+/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Next page' }));
    expect(onLoadOlder).toHaveBeenCalledTimes(1);
  });

  it('says why the next page failed under the rows already shown', () => {
    renderList({ hasMore: true, error: 'boom' });
    expect(screen.getByText('Could not load more deliveries: boom')).toBeInTheDocument();
  });
});

describe('DeliveryList filters', () => {
  const names = () =>
    within(screen.getByRole('group', { name: /Filter deliveries by outcome/ }))
      .getAllByRole('button')
      .map((b) => b.textContent?.replace(/\d/g, ''));

  it('offers an outcome with none only when it is the one chosen', () => {
    renderList({ stats: { ...EMPTY_TRIGGER_STATS, deliveries: 0 }, filter: 'missed' });
    expect(names()).toEqual(['All', 'Started', 'Failed', 'Missed']);
  });

  it('offers every outcome for all history, which has no counts', () => {
    renderList({ window: 'all' });
    expect(names()).toHaveLength(8);
  });

  it('keeps the filters while All loads again after another outcome', () => {
    const props = {
      deliveries: DELIVERIES,
      onFilterChange: vi.fn(),
      stats: STATS,
      window: '24h' as const,
      triggerId: 'trg-1',
      expandedId: null,
      onToggleExpanded: vi.fn(),
    };
    const { rerender } = renderWithProviders(<DeliveryList {...props} filter="failed" />);
    const all = screen.getByRole('button', { name: /^All/ });
    all.focus();
    rerender(<DeliveryList {...props} deliveries={[]} filter="all" loading />);
    expect(document.activeElement).toBe(all);
  });
});

describe('DeliveryList search', () => {
  it('says that it reads the loaded deliveries while there are older ones', async () => {
    renderList({ hasMore: true });
    fireEvent.change(screen.getByPlaceholderText('Search loaded deliveries…'), {
      target: { value: 'nobody' },
    });
    expect(await screen.findByText('No loaded delivery matches your search.')).toBeInTheDocument();
  });
});

describe('DeliveryList words', () => {
  it('writes each outcome and what came of it in sentence case', () => {
    renderList();
    expect(screen.getAllByText('Failed').length).toBeGreaterThan(0);
    expect(screen.getByText('Replaced by a newer event')).toBeInTheDocument();
    expect(screen.queryByText('dispatched')).toBeNull();
  });
});

describe('DeliveryList on a narrow screen', () => {
  beforeEach(() => mockViewport(false));

  it('lists the deliveries as cards, with the outcome filter as a select carrying the counts', () => {
    renderList({ window: '7d' });
    expect(screen.queryByRole('table')).toBeNull();
    const select = screen.getByRole('combobox', { name: /Filter deliveries by outcome.*last 7d/ });
    expect(within(select).getByRole('option', { name: 'All (12)' })).toBeInTheDocument();
    expect(within(select).getByRole('option', { name: 'Failed (2)' })).toBeInTheDocument();
    expect(
      screen.getByRole('button', { name: 'Show payload for delivery d-bad' }),
    ).toBeInTheDocument();
  });

  it('asks for the chosen status from the select', () => {
    const onFilterChange = vi.fn();
    renderList({ onFilterChange });
    fireEvent.change(screen.getByRole('combobox', { name: /Filter deliveries by outcome/ }), {
      target: { value: 'failed' },
    });
    expect(onFilterChange).toHaveBeenCalledWith('failed');
  });

  it('opens a card in place and reports it', () => {
    const { onToggleExpanded } = renderList();
    fireEvent.click(screen.getByRole('button', { name: 'Show payload for delivery d-bad' }));
    expect(onToggleExpanded).toHaveBeenCalledWith('d-bad');
  });

  it('closes the open card', () => {
    const { onToggleExpanded } = renderList({ expandedId: 'd-bad' });
    fireEvent.click(screen.getByRole('button', { name: 'Show payload for delivery d-bad' }));
    expect(onToggleExpanded).toHaveBeenCalledWith(null);
  });

  it('asks the server for older deliveries once every loaded card shows', () => {
    const onLoadOlder = vi.fn();
    renderList({ hasMore: true, onLoadOlder });
    fireEvent.click(screen.getByRole('button', { name: 'Load older' }));
    expect(onLoadOlder).toHaveBeenCalledTimes(1);
  });

  it('keeps the filter on screen when a filtered page is empty', () => {
    renderList({ deliveries: [], filter: 'missed' });
    expect(
      screen.getByRole('combobox', { name: /Filter deliveries by outcome/ }),
    ).toBeInTheDocument();
    expect(screen.getByText('No missed deliveries in the last 24 hours')).toBeInTheDocument();
  });
});
