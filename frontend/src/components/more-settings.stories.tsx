import type { Meta, StoryObj } from '@storybook/react';
import { Text } from '@keelgate/hades';
import { MoreSettings } from './more-settings';

const meta: Meta<typeof MoreSettings> = {
  title: 'App/Molecules/MoreSettings',
  component: MoreSettings,
  parameters: { layout: 'padded' },
  args: { children: <Text size="supporting">Settings most forms leave alone.</Text> },
};

export default meta;
type Story = StoryObj<typeof MoreSettings>;

export const Closed: Story = {};

export const Open: Story = { args: { open: true } };
