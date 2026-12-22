import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { Text } from '@keelgate/hades';

import { RecordCardView } from './record-card-view';
import type { RecordCardMore } from './record-card-view';

interface Item {
  id: string;
  name: string;
}

const items = (count: number): Item[] =>
  Array.from({ length: count }, (_, i) => ({
    id: `i${i}`,
    name: `item-${String(i).padStart(2, '0')}`,
  }));

function view(
  rows: Item[],
  extra: { more?: RecordCardMore; quickFilters?: React.ReactNode; resetKey?: string } = {},
) {
  return (
    <RecordCardView
      items={rows}
      getKey={(r) => r.id}
      noun="things"
      searchFn={(r, q) => r.name.includes(q)}
      searchPlaceholder="Search things…"
      emptyMessage="No things yet."
      emptyIcon="zap"
      renderCard={(r) => <Text>{r.name}</Text>}
      {...extra}
    />
  );
}

describe('RecordCardView', () => {
  it('shows ten cards and counts the rest', () => {
    render(view(items(25)));
    expect(screen.getByText('item-09')).toBeTruthy();
    expect(screen.queryByText('item-10')).toBeNull();
    expect(screen.getByText('Showing 10 of 25 things')).toBeTruthy();
  });

  it('goes back to the first ten for a new set of filters, keeping the search', () => {
    const { rerender } = render(view(items(25), { resetKey: 'a' }));
    fireEvent.change(screen.getByLabelText('Search things…'), { target: { value: 'item' } });
    fireEvent.click(screen.getByRole('button', { name: 'Show more' }));
    rerender(view(items(25), { resetKey: 'b' }));
    expect(screen.getByText('Showing 10 of 25 things')).toBeTruthy();
    expect(screen.getByLabelText('Search things…')).toHaveValue('item');
  });

  it('reveals ten more at a time, then offers nothing further', () => {
    render(view(items(25)));
    fireEvent.click(screen.getByRole('button', { name: 'Show more' }));
    fireEvent.click(screen.getByRole('button', { name: 'Show more' }));
    expect(screen.getByText('item-24')).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Show more' })).toBeNull();
    expect(screen.queryByRole('button', { name: 'Load older' })).toBeNull();
  });

  it('searches, and starts again from the first ten', () => {
    render(view(items(25)));
    fireEvent.click(screen.getByRole('button', { name: 'Show more' }));
    fireEvent.change(screen.getByLabelText('Search things…'), { target: { value: 'item-2' } });
    expect(screen.getByText('item-20')).toBeTruthy();
    expect(screen.queryByText('item-01')).toBeNull();
    expect(screen.getByText('Showing 5 of 5 things')).toBeTruthy();
  });

  it('says when nothing matches the search', () => {
    render(view(items(3)));
    fireEvent.change(screen.getByLabelText('Search things…'), { target: { value: 'zzz' } });
    expect(screen.getByText('No matches')).toBeTruthy();
    expect(screen.getByText('No things match "zzz".')).toBeTruthy();
  });

  it('shows the empty message when there is nothing at all', () => {
    render(view([]));
    expect(screen.getByText('No things yet')).toBeTruthy();
    expect(screen.queryByText(/^Showing/)).toBeNull();
  });

  it('keeps the caller filters on screen, even when the list is empty', () => {
    render(view([], { quickFilters: <Text>kind filter</Text> }));
    expect(screen.getByText('kind filter')).toBeTruthy();
  });

  it('asks the server for older items only once every loaded card shows', () => {
    const onLoadMore = vi.fn();
    render(view(items(12), { more: { hasMore: true, onLoadMore } }));
    expect(screen.queryByRole('button', { name: 'Load older' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'Show more' }));
    expect(screen.getByText('Showing 12 of 12+ things')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'Load older' }));
    expect(onLoadMore).toHaveBeenCalledTimes(1);
  });

  it('disables the server pager while an older page is on its way', () => {
    render(view(items(3), { more: { hasMore: true, loadingMore: true, onLoadMore: vi.fn() } }));
    expect(screen.getByRole('button', { name: 'Loading…' })).toBeDisabled();
  });
});
