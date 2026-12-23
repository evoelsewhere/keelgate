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
 * The MCP servers as rows (cards as the second view from 1100 px up), with the mode that builds one
 * client config for several of them.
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

/** Seven servers: one stale, one never read. */
export const Default: Story = {};

/** A display name far longer than a row, and a server with nothing at all. */
export const LongNames: Story = { args: { servers: [...LONG_NAMED_SERVERS, ...MOCK_SERVERS] } };

export const Empty: Story = { args: { servers: [] } };

export const LoadError: Story = { args: { servers: [], error: 'Failed to load MCP servers' } };

/** The card view, from 1100 px up. */
export const CardView: Story = {
  play: async ({ canvasElement }) => {
    await userEvent.click(await within(canvasElement).findByRole('button', { name: 'Card view' }));
  },
};

const choose =
  (...names: string[]) =>
  async ({ canvasElement }: { canvasElement: HTMLElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(await canvas.findByRole('button', { name: 'Build client config' }));
    for (const name of names) {
      await userEvent.click(await canvas.findByRole('checkbox', { name: `Choose ${name}` }));
    }
  };

/** Two servers chosen: the bar at the foot offers the config. */
export const BuildMode: Story = { play: choose('Slack', 'Linear') };

export const ConfigShown: Story = {
  play: async (context) => {
    await choose('Slack', 'Linear')(context);
    await userEvent.click(
      await within(context.canvasElement).findByRole('button', { name: 'Show config' }),
    );
    await expect(await within(document.body).findByRole('dialog')).toBeTruthy();
  },
};

/** At a phone's width (360 px): rows. */
export const Phone: Story = { ...PHONE };

/** At a tablet's width (768 px). */
export const Tablet: Story = { ...TABLET };
