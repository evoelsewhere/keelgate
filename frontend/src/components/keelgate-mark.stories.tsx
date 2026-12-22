import type { Meta, StoryObj } from '@storybook/react';
import { KeelgateMark } from './keelgate-mark';

const meta: Meta<typeof KeelgateMark> = {
  title: 'App/Shared/KeelgateMark',
  component: KeelgateMark,
  tags: ['autodocs'],
};
export default meta;

type Story = StoryObj<typeof KeelgateMark>;

export const Default: Story = { args: { size: 48 } };

export const Mono: Story = { args: { size: 48, tone: 'mono' } };
