import { afterEach, describe, expect, it, vi } from 'vitest';
import { render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { Button, Text } from '@keelgate/hades';
import { NarrowRecordList } from './narrow-record-list';

interface Item {
  id: string;
  name: string;
}

const items = (n: number): Item[] =>
  Array.from({ length: n }, (_, i) => ({ id: `id-${i}`, name: `model-${i}` }));

function renderList(
  data: Item[],
  extra: Partial<Parameters<typeof NarrowRecordList<Item>>[0]> = {},
) {
  return render(
    <NarrowRecordList
      items={data}
      getKey={(i) => i.id}
      noun="models"
      searchPlaceholder="Search models…"
      searchFn={(i, q) => i.name.includes(q)}
      emptyMessage="No models available."
      filteredEmptyMessage="No models match your filters."
      renderCard={(i) => <Text>{i.name}</Text>}
      {...extra}
    />,
  );
}

afterEach(() => vi.restoreAllMocks());

describe('NarrowRecordList', () => {
  it('shows a page of cards and counts the records', () => {
    renderList(items(45));
    expect(screen.getAllByText(/^model-/)).toHaveLength(20);
    expect(screen.getByText('45 models')).toBeInTheDocument();
  });

  it('reveals the next page on request and hides the control when none is left', async () => {
    const user = userEvent.setup();
    renderList(items(45));
    await user.click(screen.getByRole('button', { name: 'Show 20 more (25 left)' }));
    expect(screen.getAllByText(/^model-/)).toHaveLength(40);
    await user.click(screen.getByRole('button', { name: 'Show 5 more (5 left)' }));
    expect(screen.getAllByText(/^model-/)).toHaveLength(45);
    expect(screen.queryByRole('button', { name: /Show .* more/ })).not.toBeInTheDocument();
  });

  it('filters by the search box and starts over from the first page', async () => {
    const user = userEvent.setup();
    renderList(items(45));
    await user.type(screen.getByRole('searchbox', { name: 'Search models…' }), 'model-4');
    // model-4, model-40 .. model-44
    expect(screen.getAllByText(/^model-/)).toHaveLength(6);
    expect(screen.getByText('6 models')).toBeInTheDocument();
  });

  it('says why it is empty: nothing yet, or nothing matching', async () => {
    const user = userEvent.setup();
    const { unmount } = renderList([]);
    expect(screen.getByText('No models available.')).toBeInTheDocument();
    unmount();

    renderList(items(3));
    await user.type(screen.getByRole('searchbox'), 'zzz');
    expect(screen.getByText('No models match your filters.')).toBeInTheDocument();
    expect(screen.getByText('0 models')).toBeInTheDocument();
  });

  it('shows the error in place of the records, and the filters and actions around it', () => {
    renderList(items(3), {
      error: <Text>Could not load models.</Text>,
      quickFilters: <Text>filters</Text>,
      toolbarActions: <Button>Add</Button>,
    });
    expect(screen.getByText('Could not load models.')).toBeInTheDocument();
    expect(screen.queryByText('model-0')).not.toBeInTheDocument();
    expect(screen.getByText('filters')).toBeInTheDocument();
    expect(within(document.body).getByRole('button', { name: 'Add' })).toBeInTheDocument();
  });

  it('leaves the search box out when no search function is given', () => {
    renderList(items(2), { searchFn: undefined });
    expect(screen.queryByRole('searchbox')).not.toBeInTheDocument();
  });
});
