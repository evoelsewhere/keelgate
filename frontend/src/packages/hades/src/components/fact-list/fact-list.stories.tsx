import type { Meta, StoryObj } from '@storybook/react';
import { FactList } from './fact-list';

/**
 * FactList
 *
 * Label and value pairs for a detail rail or a dialog. Long values wrap; a value can be copied.
 */
const meta: Meta<typeof FactList> = {
  title: 'Hades/Molecules/FactList',
  component: FactList,
  tags: ['autodocs'],
  parameters: { layout: 'padded' },
  args: {
    facts: [
      { label: 'Status', value: 'Active' },
      { label: 'Owner', value: 'Maya Chen' },
      { label: 'Model', value: 'claude-sonnet-4-6', mono: true },
      {
        label: 'Agent ID',
        value: 'agent:tenant-8f3a21/code-reviewer',
        mono: true,
        copy: 'agent:tenant-8f3a21/code-reviewer',
      },
    ],
  },
};
export default meta;
type Story = StoryObj<typeof FactList>;

export const Default: Story = {};

export const LongText: Story = {
  args: {
    facts: [
      {
        label: 'Repository that manages this record',
        value:
          'github.com/example-corporation-platform-engineering/infrastructure-configuration-production',
        mono: true,
        copy: 'github.com/example-corporation-platform-engineering/infrastructure-configuration-production',
      },
      {
        label: 'Description',
        value:
          'Reviews every pull request on the platform repositories and leaves a comment on each line it questions.',
      },
    ],
  },
};

/** Values under their labels, for a narrow rail. */
export const Stacked: Story = { args: { ...LongText.args, stacked: true } };
