import type { ComponentProps } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { Button, Text } from '@keelgate/hades';

import { DeliveryGrid } from './delivery-grid';
import type { DeliveryRow } from '../_types';
import { makeDelivery } from '../_types/fixtures';
import { mockViewport } from './viewport-test-support';

// The table is the desktop layout; the cards have their own describe at the end.
beforeEach(() => mockViewport(true));
afterEach(() => vi.restoreAllMocks());

function many(count: number): DeliveryRow[] {
  return Array.from({ length: count }, (_, i) =>
    makeDelivery({ id: `d${i}`, triggerName: `trigger-${String(i).padStart(2, '0')}` }),
  );
}

/** One place holds the default props, so a rerender can vary just one of them. */
function grid(overrides: Partial<ComponentProps<typeof DeliveryGrid>> = {}) {
  return (
    <DeliveryGrid
      deliveries={[]}
      sourceName={(id) => `source ${id}`}
      onOpen={vi.fn()}
      emptyMessage="No deliveries yet."
      resetKey="all|"
      {...overrides}
    />
  );
}

describe('rows', () => {
  it('names the trigger and the source it arrived through', () => {
    render(grid({ deliveries: [makeDelivery()] }));
    expect(screen.getByText('gh-push')).toBeTruthy();
    expect(screen.getByText('source src-1')).toBeTruthy();
  });

  it('never wraps a uuid: an unnamed trigger shows eight characters', () => {
    render(
      grid({
        deliveries: [
          makeDelivery({ triggerName: null, triggerId: '5c0f7a1e-2b44-4f9e-9d21-77aa0f9b1c33' }),
        ],
      }),
    );
    expect(screen.getByText('5c0f7a1e')).toBeTruthy();
    expect(screen.queryByText('5c0f7a1e-2b44-4f9e-9d21-77aa0f9b1c33')).toBeNull();
  });

  it('says an arrival matched nothing rather than leaving the cell blank', () => {
    render(grid({ deliveries: [makeDelivery({ triggerName: null, triggerId: null })] }));
    expect(screen.getByText('No trigger matched')).toBeTruthy();
  });

  it('reduces a wrapped error chain to its human end', () => {
    render(
      grid({
        deliveries: [
          makeDelivery({
            status: 'failed',
            error:
              'start run: unexpected status from keelgate-agents: status 500: {"code":"internal_error","message":"failed to start run"}',
          }),
        ],
      }),
    );
    expect(screen.getByText('Failed to start run')).toBeTruthy();
    expect(screen.queryByText(/unexpected status from keelgate-agents/)).toBeNull();
  });

  it('writes the status in sentence case, "Started" for dispatched', () => {
    render(grid({ deliveries: [makeDelivery({ status: 'dispatched' })] }));
    expect(screen.getByText('Started')).toBeTruthy();
    expect(screen.queryByText('dispatched')).toBeNull();
  });

  it('links the run when the page can name its run page', () => {
    const onOpen = vi.fn();
    render(
      grid({
        deliveries: [makeDelivery({ runId: 'run_3f61' })],
        onOpen,
        runHref: () => '/agents/coder/runs/run_3f61',
      }),
    );
    const link = screen.getByRole('link', { name: 'run_3f61' });
    expect(link.getAttribute('href')).toBe('/agents/coder/runs/run_3f61');
    fireEvent.click(link);
    expect(onOpen).not.toHaveBeenCalled();
  });

  it('shows the arrival time relatively, with the exact time on hover', () => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date('2026-07-29T04:30:55Z'));
    render(grid({ deliveries: [makeDelivery()] }));
    const received = screen.getByText('6m ago');
    expect(received.getAttribute('title')).toBe('2026-07-29 04:24:55 UTC');
    vi.useRealTimers();
  });

  it('offers no event badge when the arrival named no event', () => {
    render(grid({ deliveries: [makeDelivery({ eventType: '' })] }));
    expect(screen.queryByText('push')).toBeNull();
  });

  it('opens the delivery when its row is clicked', () => {
    const onOpen = vi.fn();
    render(grid({ deliveries: [makeDelivery()], sourceName: (id) => id, onOpen }));
    fireEvent.click(screen.getByRole('row', { name: /View payload and outcome/ }));
    expect(onOpen).toHaveBeenCalledTimes(1);
  });
});

describe('pagination', () => {
  it('shows one page of twelve by default, and counts the rest', () => {
    render(grid({ deliveries: many(30) }));
    expect(screen.getByText('trigger-00')).toBeTruthy();
    expect(screen.getByText('trigger-11')).toBeTruthy();
    expect(screen.queryByText('trigger-12')).toBeNull();
    expect(screen.getByText('1–12 of 30')).toBeTruthy();
  });

  it('pages forward and back', () => {
    render(grid({ deliveries: many(30) }));
    fireEvent.click(screen.getByRole('button', { name: 'Next page' }));
    expect(screen.getByText('13–24 of 30')).toBeTruthy();

    fireEvent.click(screen.getByRole('button', { name: 'Previous page' }));
    expect(screen.getByText('trigger-00')).toBeTruthy();
  });

  it('stops at both ends', () => {
    render(grid({ deliveries: many(30) }));
    expect(screen.getByRole('button', { name: 'Previous page' }).hasAttribute('disabled')).toBe(
      true,
    );

    fireEvent.click(screen.getByRole('button', { name: 'Next page' }));
    fireEvent.click(screen.getByRole('button', { name: 'Next page' }));
    expect(screen.getByText('25–30 of 30')).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Next page' }).hasAttribute('disabled')).toBe(true);
  });

  it('returns to page one when the filters change', () => {
    const view = render(grid({ deliveries: many(30) }));
    fireEvent.click(screen.getByRole('button', { name: 'Next page' }));
    expect(screen.getByText('13–24 of 30')).toBeTruthy();

    // A page index means nothing once the rows behind it were replaced.
    view.rerender(grid({ deliveries: many(30), resetKey: 'failed|' }));
    expect(screen.getByText('1–12 of 30')).toBeTruthy();
    expect(screen.getByText('trigger-00')).toBeTruthy();
  });

  it('does not resurrect the old page when the filters come back', () => {
    const view = render(grid({ deliveries: many(30) }));
    fireEvent.click(screen.getByRole('button', { name: 'Next page' }));

    view.rerender(grid({ deliveries: many(30), resetKey: 'failed|' }));
    expect(screen.getByText('1–12 of 30')).toBeTruthy();

    view.rerender(grid({ deliveries: many(30), resetKey: 'all|' }));
    expect(screen.getByText('1–12 of 30')).toBeTruthy();
    expect(screen.getByText('trigger-00')).toBeTruthy();
  });

  it('does not strand the viewer on a page the filter emptied', () => {
    const view = render(grid({ deliveries: many(30) }));
    fireEvent.click(screen.getByRole('button', { name: 'Next page' }));

    // Same filters, fewer rows: the page index is now out of range. The
    // DataTable resets to page 0 when rerendered with a new key (resetKey
    // change) or when internal pagination clamps the page. With only 3 rows
    // the pagination footer is hidden (single page) — verify the first row is
    // visible rather than checking the footer text.
    view.rerender(grid({ deliveries: many(3) }));
    expect(screen.getByText('trigger-00')).toBeTruthy();
  });

  it('repages when the page size changes', () => {
    render(grid({ deliveries: many(30) }));
    fireEvent.change(screen.getByLabelText('deliveries per page'), { target: { value: '25' } });
    expect(screen.getByText('1–25 of 30')).toBeTruthy();
  });

  it('offers no footer when there is nothing to page', () => {
    render(grid());
    expect(screen.queryByRole('button', { name: 'Next page' })).toBeNull();
    expect(screen.getByText('No deliveries yet')).toBeTruthy();
  });
});

describe('server paging', () => {
  it('asks the feed for its next page when the next page runs past the loaded rows', () => {
    const loadOlder = vi.fn();
    render(
      grid({
        deliveries: many(12),
        paging: { loading: false, loadingMore: false, hasMore: true, error: null, loadOlder },
      }),
    );
    fireEvent.click(screen.getByRole('button', { name: 'Next page' }));
    expect(loadOlder).toHaveBeenCalledTimes(1);
  });
});

describe('on a narrow screen', () => {
  beforeEach(() => mockViewport(false));

  it('lists deliveries as cards with the outcome first', () => {
    render(grid({ deliveries: [makeDelivery({ status: 'failed', error: 'boom' })] }));
    expect(screen.queryByRole('table')).toBeNull();
    expect(screen.getByText('Failed')).toBeTruthy();
    expect(screen.getByText('gh-push')).toBeTruthy();
  });

  it('opens the delivery from its card', () => {
    const onOpen = vi.fn();
    render(grid({ deliveries: [makeDelivery()], onOpen }));
    fireEvent.click(screen.getByRole('button', { name: /View payload and outcome for delivery/ }));
    expect(onOpen).toHaveBeenCalledWith(expect.objectContaining({ id: 'd1' }));
  });

  it('asks the feed for older deliveries once every loaded card shows', () => {
    const loadOlder = vi.fn();
    render(
      grid({
        deliveries: many(3),
        paging: { loading: false, loadingMore: false, hasMore: true, error: null, loadOlder },
      }),
    );
    fireEvent.click(screen.getByRole('button', { name: 'Load older' }));
    expect(loadOlder).toHaveBeenCalledTimes(1);
  });

  it('says why there is nothing to show', () => {
    render(grid());
    expect(screen.getByText('No deliveries yet')).toBeTruthy();
  });
});

describe('without rows', () => {
  const paging = {
    loading: false,
    loadingMore: false,
    hasMore: false,
    error: null,
    loadOlder: vi.fn(),
  };

  it.each([true, false])('says what the list will hold (wide: %s)', (wide) => {
    mockViewport(wide);
    render(grid({ emptyMessage: 'No deliveries in the last 24 hours.' }));
    expect(screen.getByText('No deliveries in the last 24 hours')).toBeTruthy();
    expect(
      screen.getByText(
        'Each webhook, message or scheduled time that reaches a trigger appears here.',
      ),
    ).toBeTruthy();
  });

  it.each([true, false])('says that they did not load and tries again (wide: %s)', (wide) => {
    mockViewport(wide);
    const retry = vi.fn();
    render(grid({ paging: { ...paging, error: 'Service is down.', retry } }));
    expect(screen.getByRole('alert').textContent).toContain('Deliveries did not load');
    expect(screen.getByRole('alert').textContent).toContain('Service is down.');
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
    expect(retry).toHaveBeenCalledOnce();
  });

  it.each([true, false])('keeps the filters while loading (wide: %s)', (wide) => {
    mockViewport(wide);
    render(grid({ paging: { ...paging, loading: true }, quickFilters: <Text>a filter</Text> }));
    expect(screen.getByRole('status', { name: 'Loading deliveries' })).toBeTruthy();
    expect(screen.getByText('a filter')).toBeTruthy();
  });

  it.each([true, false])('keeps the focus on a filter that leaves none (wide: %s)', (wide) => {
    mockViewport(wide);
    const filter = <Button>a filter</Button>;
    const { rerender } = render(grid({ deliveries: [makeDelivery()], quickFilters: filter }));
    const button = screen.getByRole('button', { name: 'a filter' });
    button.focus();
    rerender(grid({ deliveries: [], quickFilters: filter, filtered: true }));
    expect(document.activeElement).toBe(button);
  });

  it.each([true, false])('offers to clear a filter that leaves none (wide: %s)', (wide) => {
    mockViewport(wide);
    const onClearFilters = vi.fn();
    render(grid({ filtered: true, onClearFilters }));
    fireEvent.click(screen.getByRole('button', { name: 'Clear filters' }));
    expect(onClearFilters).toHaveBeenCalledOnce();
  });
});

describe('the search while older deliveries are not loaded', () => {
  const paging = {
    loading: false,
    loadingMore: false,
    hasMore: true,
    error: null,
    loadOlder: vi.fn(),
  };

  it.each([
    ['the table', true, 'No loaded delivery matches your search.'],
    ['cards', false, 'No loaded deliveries match "nobody".'],
  ])('says on %s that it reads the loaded ones', async (_, wide, none) => {
    mockViewport(wide);
    render(grid({ deliveries: many(2), paging }));
    fireEvent.change(screen.getByPlaceholderText('Search loaded deliveries…'), {
      target: { value: 'nobody' },
    });
    expect(await screen.findByText(none)).toBeTruthy();
  });
});
