import type { Meta, StoryObj } from '@storybook/react';
import { ItemStateWords } from './item-state-words';

const meta: Meta<typeof ItemStateWords> = {
  title: 'App/Atoms/ItemStateWords',
  component: ItemStateWords,
};

export default meta;
type Story = StoryObj<typeof ItemStateWords>;

export const ManagedInFiles: Story = {
  args: { item: { managed_by: 'file', state: 'connected' } },
};

export const StillConnecting: Story = {
  args: { item: { managed_by: 'console', state: 'connecting' } },
};
