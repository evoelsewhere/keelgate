import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { Text } from '@keelgate/hades';
import { RecordCard } from './record-card';
import { RecordList } from './record-list';

interface Row {
  id: string;
  name: string;
}
const ROWS: Row[] = [
  { id: '1', name: 'Code reviewer' },
  { id: '2', name: 'Triage bot' },
  { id: '3', name: 'Coder' },
];

function list(props: Partial<Parameters<typeof RecordList<Row>>[0]> = {}) {
  return render(
    <RecordList
      data={ROWS}
      getRowKey={(r) => r.id}
      noun="agents"
      searchPlaceholder="Search agents"
      searchFn={(r, q) => r.name.toLowerCase().includes(q.toLowerCase())}
      renderItem={(r) => <RecordCard title={r.name} />}
      {...props}
    />,
  );
}

describe('RecordList', () => {
  it('shows a card per row and the count', () => {
    list();
    expect(screen.getByText('Code reviewer')).toBeInTheDocument();
    expect(screen.getByText('Triage bot')).toBeInTheDocument();
    expect(screen.getByText('3 agents')).toBeInTheDocument();
  });

  it('counts one row in the singular', () => {
    list({ data: ROWS.slice(0, 1) });
    expect(screen.getByText('1 agent')).toBeInTheDocument();
  });

  it('leaves the count out where another control has it', () => {
    list({ showCount: false });
    expect(screen.getByText('Triage bot')).toBeInTheDocument();
    expect(screen.queryByText('3 agents')).toBeNull();
  });

  it('passes the search text in lower case, as the table does', () => {
    list({ searchFn: (r, q) => r.name.toLowerCase().includes(q) });
    fireEvent.change(screen.getByRole('searchbox', { name: 'Search agents' }), {
      target: { value: 'TRIAGE' },
    });
    expect(screen.getByText('Triage bot')).toBeInTheDocument();
  });

  it('narrows the cards by the search text and says how many are left', () => {
    list();
    fireEvent.change(screen.getByRole('searchbox', { name: 'Search agents' }), {
      target: { value: 'cod' },
    });
    expect(screen.getByText('Code reviewer')).toBeInTheDocument();
    expect(screen.getByText('Coder')).toBeInTheDocument();
    expect(screen.queryByText('Triage bot')).toBeNull();
    expect(screen.getByText('2 of 3 agents')).toBeInTheDocument();
  });

  it('says so when the search matches nothing', () => {
    list({ filteredEmptyMessage: 'No agents match your search.' });
    fireEvent.change(screen.getByRole('searchbox', { name: 'Search agents' }), {
      target: { value: 'zzz' },
    });
    expect(screen.getByText('No agents match your search.')).toBeInTheDocument();
  });

  it('orders the cards by the text it is given', () => {
    const { container } = list({ sortBy: (r) => r.name });
    const text = container.textContent ?? '';
    expect(text.indexOf('Code reviewer')).toBeLessThan(text.indexOf('Coder'));
    expect(text.indexOf('Coder')).toBeLessThan(text.indexOf('Triage bot'));
  });

  it('has no search box when it is given no search function', () => {
    list({ searchFn: undefined as never });
    expect(screen.queryByRole('searchbox')).toBeNull();
  });

  it("shows the page's own state in place of the cards", () => {
    list({ bodyState: <Text>Loading agents</Text> });
    expect(screen.getByText('Loading agents')).toBeInTheDocument();
    expect(screen.queryByText('Coder')).toBeNull();
  });

  it('draws the rows as one card', () => {
    const { container } = list();
    const card = container.querySelector('[data-slot="record-card-list"]') as HTMLElement;
    expect(card.children).toHaveLength(3);
  });

  it('offers "Clear filters" when a search matches nothing, and restores every row', () => {
    const onClearFilters = vi.fn();
    list({ onClearFilters });
    fireEvent.change(screen.getByRole('searchbox', { name: 'Search agents' }), {
      target: { value: 'zzz' },
    });
    fireEvent.click(screen.getByRole('button', { name: 'Clear filters' }));
    expect(screen.getByText('3 agents')).toBeInTheDocument();
    expect(onClearFilters).toHaveBeenCalledOnce();
  });

  it('offers it for a filter the page holds', () => {
    const onClearFilters = vi.fn();
    list({ data: [], filtered: true, onClearFilters });
    fireEvent.click(screen.getByRole('button', { name: 'Clear filters' }));
    expect(onClearFilters).toHaveBeenCalledOnce();
  });
});
