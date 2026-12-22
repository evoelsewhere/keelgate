import type { Meta, StoryObj } from '@storybook/react';
import { Button, Icon } from '@keelgate/hades';
import { PageHeader } from './page-header';
import { PHONE, TABLET } from './story-viewports';

/**
 * PageHeader
 *
 * The title, description and actions every dashboard page opens with. The actions sit beside the
 * title from `lg` and wrap under it below, so they never run off a narrow screen.
 */
const meta: Meta<typeof PageHeader> = {
  title: 'App/Molecules/PageHeader',
  component: PageHeader,
  tags: ['autodocs'],
  parameters: { layout: 'padded' },
  args: {
    title: 'Agents',
    description: 'Manage agent definitions and start runs.',
    actions: (
      <>
        <Button variant="outline">
          <Icon name="play" size="xs" />
          New Run
        </Button>
        <Button>
          <Icon name="plus" size="xs" />
          New Agent
        </Button>
      </>
    ),
  },
};
export default meta;
type Story = StoryObj<typeof PageHeader>;

export const Default: Story = {};

export const TitleOnly: Story = { args: { description: undefined, actions: undefined } };

export const LongDescription: Story = {
  args: {
    title: 'Environments',
    description:
      'An environment is a sandbox an agent can run in: a sandbox image, a size, and the egress hosts and connections agents get with it. Attach environments to an agent on its configuration page.',
  },
};

export const Phone: Story = { ...PHONE, parameters: { ...PHONE.parameters, layout: 'fullscreen' } };

export const Tablet: Story = {
  ...TABLET,
  parameters: { ...TABLET.parameters, layout: 'fullscreen' },
};
