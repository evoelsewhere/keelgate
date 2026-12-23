import type { Meta, StoryObj } from '@storybook/react';
import { DeleteItemDialog } from './delete-item-dialog';

const meta: Meta<typeof DeleteItemDialog> = {
  title: 'App/Organisms/DeleteItemDialog',
  component: DeleteItemDialog,
  parameters: { nextjs: { appDirectory: true } },
  args: {
    kind: 'connections',
    name: 'acme-api',
    title: 'Delete acme-api',
    description: 'Its stored credential is removed. This cannot be undone.',
    onClose: () => {},
    onDeleted: () => {},
  },
};

export default meta;
type Story = StoryObj<typeof DeleteItemDialog>;

export const Default: Story = {};
