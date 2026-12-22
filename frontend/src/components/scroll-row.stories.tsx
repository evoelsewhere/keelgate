import type { Meta, StoryObj } from '@storybook/react';
import { SegmentedControl } from '@keelgate/hades';
import { ScrollRow } from './scroll-row';
import { PHONE } from './story-viewports';

/**
 * ScrollRow
 *
 * A row of controls wider than its container scrolls inside its own box, so the page does not.
 */
const meta: Meta<typeof ScrollRow> = {
  title: 'App/Atoms/ScrollRow',
  component: ScrollRow,
  tags: ['autodocs'],
  parameters: { layout: 'padded', ...PHONE.parameters },
  globals: PHONE.globals,
};
export default meta;
type Story = StoryObj<typeof ScrollRow>;

const OPTIONS = [
  'All',
  'Runs',
  'Sandboxes',
  'Agents',
  'Environments',
  'Triggers',
  'Budgets',
  'Identity',
  'Policy',
].map((label) => ({ value: label.toLowerCase(), label }));

export const NineOptions: Story = {
  render: () => (
    <ScrollRow>
      <SegmentedControl aria-label="Category" value="all" onChange={() => {}} options={OPTIONS} />
    </ScrollRow>
  ),
};
