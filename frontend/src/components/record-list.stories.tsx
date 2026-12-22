import type { Meta, StoryObj } from '@storybook/react';
import { Badge } from '@keelgate/hades';
import { RecordCard } from './record-card';
import { RecordList } from './record-list';
import { PHONE } from './story-viewports';

interface Row {
  id: string;
  name: string;
  slug: string;
  state: 'Healthy' | 'Provisioning';
  runs: number;
}
const ROWS: Row[] = [
  { id: '1', name: 'Code Reviewer', slug: 'code-reviewer', state: 'Healthy', runs: 2 },
  { id: '2', name: 'Coder', slug: 'coder', state: 'Healthy', runs: 1 },
  { id: '3', name: 'Triage Bot', slug: 'triage-bot', state: 'Provisioning', runs: 0 },
  { id: '4', name: 'Release Notes', slug: 'release-notes', state: 'Healthy', runs: 0 },
];

/**
 * RecordList
 *
 * The narrow form of a table: the table's search, a count and one card per row. A page swaps it in
 * for its `DataTable` below the table breakpoint.
 */
const meta: Meta<typeof RecordList<Row>> = {
  title: 'App/Molecules/RecordList',
  component: RecordList,
  tags: ['autodocs'],
  parameters: { layout: 'padded', ...PHONE.parameters },
  globals: PHONE.globals,
  args: {
    data: ROWS,
    getRowKey: (r) => r.id,
    noun: 'agents',
    searchPlaceholder: 'Search agents…',
    searchFn: (r, q) => r.name.toLowerCase().includes(q.toLowerCase()),
    filteredEmptyMessage: 'No agents match your search.',
    renderItem: (r) => (
      <RecordCard
        title={r.name}
        subtitle={r.slug}
        trailing={<Badge variant={r.state === 'Healthy' ? 'healthy' : 'pending'}>{r.state}</Badge>}
        fields={[{ label: 'Active runs', value: String(r.runs) }]}
        onClick={() => {}}
        label={`Open ${r.name}`}
      />
    ),
  },
};
export default meta;
type Story = StoryObj<typeof RecordList<Row>>;

export const Default: Story = {};

export const Empty: Story = { args: { data: [], emptyMessage: 'No agents yet.' } };
