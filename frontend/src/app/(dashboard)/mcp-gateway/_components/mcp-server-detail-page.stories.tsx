import type { Meta, StoryObj } from '@storybook/react';
import { userEvent, within } from 'storybook/test';
import { dashboardPage } from '@keelgate/storybook/dashboard-frame';
import type { McpCatalogTool } from '@keelgate/shared/api';
import {
  DEFAULT_INTEGRATIONS,
  listOf,
} from '../../integrations/_components/integrations-mock-data';
import McpServerDetailLoading from '../[server]/loading';
import { McpServerDetailShell } from './mcp-server-detail-shell';
import {
  CONSOLE_SERVER,
  GITHUB,
  GITHUB_TOOLS,
  KEELGATE,
  KEELGATE_TOOLS,
  POSTGRES,
  SLACK,
  SLACK_TOOLS,
} from './mcp-mock-data';
import { PHONE, TABLET } from '@keelgate/components/story-viewports';

/** One MCP server: its tools by group, how to connect a client and what it is. */
const meta: Meta<typeof McpServerDetailShell> = {
  title: 'Pages/MCP Servers/Detail',
  component: McpServerDetailShell,
  parameters: {
    layout: 'fullscreen',
    nextjs: { appDirectory: true, navigation: { pathname: `/mcp-gateway/${GITHUB.name}` } },
  },
  // The integrations list names the connection an Integration's server mints its credential from.
  decorators: [dashboardPage({ 'GET /api/integrations': { data: listOf(DEFAULT_INTEGRATIONS) } })],
};

export default meta;
type Story = StoryObj<typeof McpServerDetailShell>;

/** The address of a server's page, which the breadcrumb reads. */
const at = (slug: string) => ({
  nextjs: { appDirectory: true, navigation: { pathname: `/mcp-gateway/${slug}` } },
});

const github = { serverSlug: GITHUB.name, server: GITHUB, tools: GITHUB_TOOLS, error: null };

/** A GitHub Integration's server: 24 tools in five groups, folded. */
export const ManyTools: Story = { args: github };

/** A server given the caller's token: it acts as you. */
export const ActsAsYou: Story = {
  parameters: at('keelgate'),
  args: { serverSlug: 'keelgate', server: KEELGATE, tools: KEELGATE_TOOLS, error: null },
};

/** Three groups, so all open, and nine tools. */
export const FewGroups: Story = {
  parameters: at('slack'),
  args: { serverSlug: 'slack', server: SLACK, tools: SLACK_TOOLS, error: null },
};

/** Eight tools or fewer: Connect comes first and the page is one column. */
export const FewTools: Story = {
  parameters: at('slack'),
  args: {
    serverSlug: 'slack',
    server: { ...SLACK, tool_count: 4 },
    tools: SLACK_TOOLS.slice(0, 4),
    error: null,
  },
};

/** A tool's row opened, to its scope. */
export const ToolOpen: Story = {
  parameters: at('slack'),
  args: { serverSlug: 'slack', server: SLACK, tools: SLACK_TOOLS, error: null },
  play: async ({ canvasElement }) => {
    await userEvent.click(
      await within(canvasElement).findByRole('button', { name: /^chat\.post_message/ }),
    );
  },
};

const LONG_SLUG = 'internal-engineering-productivity-metrics-warehouse-eu-west';
const LONG_TOOLS: McpCatalogTool[] = Array.from({ length: 63 }, (_, i) => {
  const name = `deployment-frequency-and-lead-time.list_change_failure_rate_incidents_${i + 1}`;
  return {
    tenant_id: 'ten_1',
    server_slug: LONG_SLUG,
    tool_name: name,
    scope: `mcp:${LONG_SLUG}:${name.replace('.', ':')}:use`,
    description:
      'Read the change failure rate of every team, with the incidents behind it and the deployments that started them, over the window you give.',
  };
});

/** 63 tools with names and descriptions far longer than a phone is wide. */
export const LongNames: Story = {
  parameters: at(LONG_SLUG),
  args: {
    serverSlug: LONG_SLUG,
    server: {
      ...SLACK,
      name: LONG_SLUG,
      display_name: 'Engineering productivity metrics warehouse (EU West, production replica)',
      tool_count: LONG_TOOLS.length,
    },
    tools: LONG_TOOLS,
    error: null,
  },
};

/** Not read for a day. */
export const Stale: Story = {
  parameters: at(POSTGRES.name),
  args: {
    serverSlug: POSTGRES.name,
    server: POSTGRES,
    tools: GITHUB_TOOLS.slice(0, 3).map((t) => ({ ...t, server_slug: POSTGRES.name })),
    error: null,
  },
};

/** Never read, so no tools. */
export const NeverRead: Story = {
  parameters: at(POSTGRES.name),
  args: {
    serverSlug: POSTGRES.name,
    server: { ...POSTGRES, status: 'unknown', last_synced: '', tool_count: 0, domains: [] },
    tools: [],
    error: null,
  },
};

export const LoadError: Story = {
  args: {
    serverSlug: GITHUB.name,
    server: null,
    tools: [],
    error: 'Failed to load the MCP server',
  },
};

export const NotFound: Story = {
  parameters: at('jira'),
  args: { serverSlug: 'jira', server: null, tools: [], error: null },
};

export const Loading: Story = { args: github, render: () => <McpServerDetailLoading /> };

/** At a phone's width (360 px). */
export const Phone: Story = { args: github, ...PHONE };

/** At a tablet's width (768 px). */
export const Tablet: Story = { args: github, ...TABLET };

const CONSOLE = { serverSlug: CONSOLE_SERVER.name, server: CONSOLE_SERVER, tools: [], error: null };

/** A console server, with the actions that change it. */
export const Console: Story = { args: CONSOLE, parameters: at(CONSOLE_SERVER.name) };

const act =
  (...names: string[]) =>
  async ({ canvasElement }: { canvasElement: HTMLElement }) => {
    await userEvent.click(await within(canvasElement).findByRole('button', { name: names[0]! }));
    for (const name of names.slice(1)) {
      await userEvent.click(await within(document.body).findByRole('button', { name }));
    }
  };

export const ConsoleEdit: Story = { ...Console, play: act('Edit') };

export const ConsoleReplaceCredential: Story = { ...Console, play: act('Replace credential') };

export const ConsoleDelete: Story = { ...Console, play: act('Delete') };

/** Saved a moment ago: the gateway has not read it yet. */
export const ConsoleConnecting: Story = {
  args: {
    ...CONSOLE,
    server: {
      ...CONSOLE_SERVER,
      tool_count: 0,
      status: 'unknown',
      last_synced: '',
      item: { ...CONSOLE_SERVER.item, state: 'connecting' },
    },
  },
  parameters: at(CONSOLE_SERVER.name),
};
