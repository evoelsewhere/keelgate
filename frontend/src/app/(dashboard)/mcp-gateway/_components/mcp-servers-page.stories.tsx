import type { Meta, StoryObj } from '@storybook/react';
import { expect, userEvent, within } from 'storybook/test';
import { dashboardPage, sessionRoutes } from '@keelgate/storybook/dashboard-frame';
import {
  DEFAULT_INTEGRATIONS,
  listOf,
} from '../../integrations/_components/integrations-mock-data';
import { McpServersPage } from './mcp-servers-page';
import { CONSOLE_SERVER, LONG_NAMED_SERVERS, MOCK_SERVERS } from './mcp-mock-data';
import { mockApi } from '@keelgate/storybook/mock-api';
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

const fillServer = async (canvasElement: HTMLElement) => {
  await userEvent.click(await within(canvasElement).findByRole('button', { name: 'Add server' }));
  const body = within(document.body);
  await userEvent.type(await body.findByLabelText('Display name'), 'Issue tracker');
  await userEvent.type(body.getByLabelText('Address'), 'https://mcp.tracker.example/mcp');
  await userEvent.click(body.getByRole('button', { name: 'Add credential header' }));
  await userEvent.type(body.getByLabelText('Credential header 1 name'), 'Authorization');
  await userEvent.type(body.getByLabelText('Credential header 1 prefix'), 'Bearer ');
  await userEvent.type(body.getByLabelText('Credential header 1 value'), 'example-value');
};

/** A server in the console that is still connecting. */
export const Connecting: Story = {
  args: {
    servers: [
      ...MOCK_SERVERS,
      { ...CONSOLE_SERVER, item: { ...CONSOLE_SERVER.item, state: 'connecting' } },
    ],
  },
};

export const AddDialog: Story = {
  play: async ({ canvasElement }) => fillServer(canvasElement),
};

export const TestPassed: Story = {
  decorators: [
    mockApi({
      // The innermost mock answers every call, the session's too.
      ...sessionRoutes(),
      'POST /api/mcp-servers/test': {
        ok: true,
        tools: [
          { name: 'issues.create', description: 'Open an issue with labels and a body.' },
          { name: 'issues.list', description: 'List issues filtered by state or assignee.' },
        ],
      },
    }),
  ],
  play: async ({ canvasElement }) => {
    await fillServer(canvasElement);
    await userEvent.click(within(document.body).getByRole('button', { name: 'Test connection' }));
  },
};

export const TestFailed: Story = {
  decorators: [
    mockApi({
      ...sessionRoutes(),
      'POST /api/mcp-servers/test': { ok: false, reason: 'unauthorized' },
    }),
  ],
  play: TestPassed.play!,
};
