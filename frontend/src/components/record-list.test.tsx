import { describe, expect, it } from 'vitest';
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
});
