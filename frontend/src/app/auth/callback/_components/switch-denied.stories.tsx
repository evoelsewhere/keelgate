import type { Meta, StoryObj } from '@storybook/react';
import { SwitchDenied } from './switch-denied';

/** Shown when a tenant switch does not happen. The person stays in the current tenant. */
const meta: Meta<typeof SwitchDenied> = {
  title: 'Pages/Sign-in/Switch denied',
  component: SwitchDenied,
  parameters: { layout: 'fullscreen' },
  args: { reason: 'refused', onContinue: () => undefined },
};

export default meta;
type Story = StoryObj<typeof SwitchDenied>;

export const Default: Story = {
  args: { tenantName: 'Example Data', currentName: 'Example Platform' },
};

/** The session could not be read, so neither tenant has a name. */
export const NamesUnknown: Story = {};

export const LongNames: Story = {
  args: {
    tenantName: 'Example Data Platform, Analytics and Machine Learning Infrastructure',
    currentName: 'Example Platform Engineering and Developer Experience',
  },
};

export const ProviderUnavailable: Story = { args: { reason: 'unavailable' } };
