import * as React from 'react';
import type { Meta, StoryObj } from '@storybook/react';
import { MetricStrip, type Metric } from './metric-strip';

/**
 * MetricStrip
 *
 * A page's summary figures on one card, divided by hairlines. A figure can filter the list below.
 */
const meta: Meta<typeof MetricStrip> = {
  title: 'Hades/Molecules/MetricStrip',
  component: MetricStrip,
  tags: ['autodocs'],
  parameters: { layout: 'padded' },
};

export default meta;
type Story = StoryObj<typeof MetricStrip>;

const FIGURES: Metric[] = [
  { id: 'runs', label: 'Runs', value: 46, hint: '38 triggered, 8 manual' },
  { id: 'completed', label: 'Completed', value: 41, tone: 'healthy', hint: '89% success' },
  { id: 'failed', label: 'Failed', value: 5, tone: 'error', hint: 'Last 7 days' },
  { id: 'duration', label: 'Median duration', value: '3m 52s', hint: '46 finished' },
  { id: 'tokens', label: 'Tokens', value: '7.2M', hint: '76% cached' },
  { id: 'spend', label: 'Spend', value: '$41.80', hint: 'Up 12% on the 7 days before' },
];

export const Default: Story = {
  args: { 'aria-label': 'Run figures', metrics: FIGURES },
};

/** Three figures: on a phone the odd last one takes the whole row. */
export const Three: Story = {
  args: { 'aria-label': 'Run figures', metrics: FIGURES.slice(0, 3) },
};

function Filtering() {
  const [state, setState] = React.useState<string | null>('failed');
  const filter = (id: string): Partial<Metric> => ({
    selected: state === id,
    onSelect: () => setState((current) => (current === id ? null : id)),
  });
  return (
    <MetricStrip
      aria-label="Triggers by state"
      metrics={[
        { id: 'all', label: 'Triggers', value: 13, hint: '4 kinds' },
        {
          id: 'active',
          label: 'Active',
          value: 10,
          tone: 'healthy',
          hint: 'Ready to fire',
          ...filter('active'),
        },
        {
          id: 'paused',
          label: 'Paused',
          value: 2,
          tone: 'degraded',
          hint: 'Not firing',
          ...filter('paused'),
        },
        {
          id: 'failed',
          label: 'Failing',
          value: 1,
          tone: 'error',
          hint: 'Last delivery failed',
          ...filter('failed'),
        },
      ]}
    />
  );
}

/** Figures that filter the list below are toggle buttons. */
export const Filters: Story = { render: () => <Filtering /> };

export const Loading: Story = {
  args: { 'aria-label': 'Run figures', metrics: FIGURES, loading: true },
};

/** A note takes two lines at most; its full text is the title. */
export const LongText: Story = {
  args: {
    'aria-label': 'Spend figures',
    metrics: [
      {
        id: 'spend',
        label: 'Estimated spend across every agent and team',
        value: '$1,284,930.55',
        tone: 'degraded',
        hint: 'Of which platform-dependency-upgrade-and-database-migration spent the most',
      },
      { id: 'tokens', label: 'Tokens', value: '12,409,882,114', hint: 'No usage recorded' },
    ],
  },
};

export const Phone: Story = {
  args: { 'aria-label': 'Run figures', metrics: FIGURES.slice(0, 5) },
  parameters: {
    viewport: {
      options: { phone: { name: 'Phone 375', styles: { width: '375px', height: '812px' } } },
    },
  },
  globals: { viewport: { value: 'phone' } },
};
