import type { Meta, StoryObj } from '@storybook/react';
import { expect, userEvent, within } from 'storybook/test';
import { dashboardPage } from '@keelgate/storybook/dashboard-frame';
import {
  DEFAULT_INTEGRATIONS,
  listOf,
} from '../../integrations/_components/integrations-mock-data';
import { McpServersPage } from './mcp-servers-page';
import { LONG_NAMED_SERVERS, MOCK_SERVERS } from './mcp-mock-data';
import { PHONE, TABLET } from '@keelgate/components/story-viewports';

/**
 * The MCP servers list: health first (healthy, stale and unknown counts), then the servers as cards
 * (a table from a tablet width up), with a selection bar that builds a client config.
 */
const meta: Meta<typeof McpServersPage> = {
  title: 'Pages/MCP Servers/List',
  component: McpServersPage,
  parameters: {
    layout: 'fullscreen',
    nextjs: {
      appDirectory: true,
      navigation: { pathname: '/integrations', query: { tab: 'mcp-servers' } },
    },
  },
  decorators: [dashboardPage({ 'GET /api/integrations': { data: listOf(DEFAULT_INTEGRATIONS) } })],
  args: { servers: MOCK_SERVERS, error: null },
};

export default meta;
type Story = StoryObj<typeof McpServersPage>;

/** Seven servers, one stale and one unknown. */
export const Default: Story = {};

/** A display name and a capability list far longer than the card, and a server with nothing at all. */
export const LongNames: Story = { args: { servers: [...LONG_NAMED_SERVERS, ...MOCK_SERVERS] } };

export const Empty: Story = { args: { servers: [] } };

export const LoadError: Story = { args: { servers: [], error: 'Failed to load MCP servers' } };

/** The table view, from a tablet width up. */
export const TableView: Story = {
  play: async ({ canvasElement }) => {
    await userEvent.click(await within(canvasElement).findByRole('button', { name: 'List view' }));
  },
};

/** One server ticked: the selection bar offers Build config. */
export const Selected: Story = {
  play: async ({ canvasElement }) => {
    await userEvent.click(await within(canvasElement).findByLabelText('Select Slack'));
    await expect(await within(document.body).findByText('1 selected')).toBeTruthy();
  },
};

/** At a phone's width (360 px): cards, stacked sections, full-width controls. */
export const Phone: Story = { ...PHONE };

/** At a tablet's width (768 px): the narrowest width with the sidebar rail and tables. */
export const Tablet: Story = { ...TABLET };
