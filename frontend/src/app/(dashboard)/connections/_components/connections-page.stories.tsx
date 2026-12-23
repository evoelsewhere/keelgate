import type { Meta, StoryObj } from '@storybook/react';
import { userEvent, within } from 'storybook/test';
import { dashboardPage } from '@keelgate/storybook/dashboard-frame';
import { ConnectionsPage } from './connections-page';
import { LONG_CONNECTIONS, MOCK_CONNECTIONS } from './connections-mock-data';
import { PHONE, TABLET } from '@keelgate/components/story-viewports';

/**
 * The connections list: a table from a tablet width up, one card per connection below it. A row
 * or card opens the detail with every grantable action and every agent that uses the connection.
 */
const meta: Meta<typeof ConnectionsPage> = {
  title: 'Pages/Connections',
  component: ConnectionsPage,
  parameters: {
    layout: 'fullscreen',
    nextjs: {
      appDirectory: true,
      navigation: { pathname: '/integrations', query: { tab: 'connections' } },
    },
  },
  decorators: [dashboardPage()],
  args: { rows: MOCK_CONNECTIONS, error: null },
};

export default meta;
type Story = StoryObj<typeof ConnectionsPage>;

export const Default: Story = {};

/** A very long name, a 64-character agent name and a connection nine agents attach. */
export const LongIdentifiers: Story = { args: { rows: LONG_CONNECTIONS } };

export const Empty: Story = { args: { rows: [] } };

export const LoadError: Story = {
  args: { rows: [], error: 'Failed to load connections: egress gateway unreachable (503).' },
};

/** Agent usage could not be read, so the list says so above the rows. */
export const UsageUnavailable: Story = {
  args: { usedByError: 'The agents could not be read.' },
};

/** The detail of the connection with the most actions and agents. */
export const DetailOpen: Story = {
  args: { rows: LONG_CONNECTIONS },
  play: async ({ canvasElement }) => {
    await userEvent.click(
      await within(canvasElement).findByLabelText(
        'View details for constellation-kubernetes-cluster-eu-west-production-primary',
      ),
    );
  },
};

/** A connection that declares no actions: the dialog says nothing can be granted on it. */
export const DetailNoActions: Story = {
  play: async ({ canvasElement }) => {
    await userEvent.click(
      await within(canvasElement).findByLabelText('View details for legacy-webhook'),
    );
  },
};

/** At a phone's width (360 px): rows, stacked sections, full-width controls. */
export const Phone: Story = { ...PHONE };

/** At a tablet's width (768 px): the narrowest width with the sidebar rail and tables. */
export const Tablet: Story = { ...TABLET };
