import type { Meta, StoryObj } from '@storybook/react';
import { Button, Icon } from '@keelgate/hades';
import { NewTabLink } from './new-tab-link';

/** A link that opens in a new tab; the component around it gives it its look. */
const meta: Meta<typeof NewTabLink> = {
  title: 'App/Atoms/NewTabLink',
  component: NewTabLink,
};
export default meta;

export const InAButton: StoryObj<typeof NewTabLink> = {
  render: () => (
    <Button asChild variant="outline" size="sm">
      <NewTabLink href="/agents/pr-summariser/runs/run-1">
        <Icon name="external-link" size="xs" label="" />
        Open run
      </NewTabLink>
    </Button>
  ),
};
