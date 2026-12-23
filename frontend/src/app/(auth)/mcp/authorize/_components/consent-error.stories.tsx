import type { Meta, StoryObj } from '@storybook/react';
import { ConsentError } from './consent-error';

/** A consent request that cannot be offered: nothing to decide, and no redirect. */
const meta: Meta<typeof ConsentError> = {
  title: 'Pages/MCP consent/Error',
  component: ConsentError,
  parameters: { layout: 'fullscreen' },
};

export default meta;
type Story = StoryObj<typeof ConsentError>;

export const InvalidRequest: Story = {
  args: {
    title: 'Invalid request',
    message: 'The redirect address is not registered for this application.',
  },
};

export const UnknownApplication: Story = {
  args: {
    title: 'Unknown application',
    message: 'This application is not registered with keelgate.',
  },
};
