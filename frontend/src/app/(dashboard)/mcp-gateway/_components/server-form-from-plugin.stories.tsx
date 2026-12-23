/** @tier 3 — mcp-gateway-scoped. The MCP server form a plugin fills in, and why it may not open. */

import type { Meta, StoryObj } from '@storybook/react';
import { mockApi } from '@keelgate/storybook/mock-api';
import { bundlesPage } from '../../catalogs/_components/bundle-story-fixtures';
import { OPTIONS_PLUGIN } from '../../catalogs/_components/plugin-story-fixtures';
import { ServerFormFromPlugin } from './server-form-from-plugin';

const FILLED = {
  ...OPTIONS_PLUGIN,
  components: OPTIONS_PLUGIN.components.map((part) =>
    part.name === 'slack'
      ? {
          ...part,
          filled: {
            url: 'https://${SUBDOMAIN}.slack.example.com/mcp',
            headers: [
              { name: 'Authorization', credential: true, prefix: 'Bearer ', label: 'Bot token' },
              { name: 'X-Region', value: 'us' },
            ],
          },
        }
      : part,
  ),
};

const meta: Meta<typeof ServerFormFromPlugin> = {
  title: 'Pages/Integrations/MCP server from a plugin',
  component: ServerFormFromPlugin,
  parameters: {
    nextjs: { appDirectory: true, navigation: { pathname: '/integrations' } },
  },
  args: { add: 'official/support-desk/slack', servers: [] },
  decorators: [bundlesPage({ 'GET /api/skills/plugins/:source/:name': () => ({ data: FILLED }) })],
};
export default meta;
type Story = StoryObj<typeof ServerFormFromPlugin>;

/** The address has a `${NAME}` to fill, and the secret field carries its title. */
export const Filled: Story = {};

export const Impossible: Story = { args: { add: 'official/support-desk/zendesk' } };

export const NoSuchServer: Story = { args: { add: 'official/support-desk/nothing' } };

export const Loading: Story = {
  decorators: [
    mockApi({ 'GET /api/skills/plugins/:source/:name': () => new Promise<never>(() => {}) }),
  ],
};

export const PluginDidNotLoad: Story = {
  decorators: [
    mockApi({
      'GET /api/skills/plugins/:source/:name': () => new Response(null, { status: 502 }),
    }),
  ],
};
