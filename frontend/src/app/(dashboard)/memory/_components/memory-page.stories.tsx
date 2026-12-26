import type { Meta, StoryObj } from '@storybook/react';
import { expect, userEvent, waitFor, within } from 'storybook/test';
import { ALL_NAV_SCOPES, dashboardPage, sessionRoutes } from '@keelgate/storybook/dashboard-frame';
import MemoryLayout from '../layout';
import { ALL_MEMORIES, REPOSITORIES, listOf } from './memory-mock-data';
import { MemoryPage } from './memory-page';

/** The Memory page: the repositories that have memories, then one repository's list. */
const meta: Meta<typeof MemoryPage> = {
  title: 'Pages/Memory',
  component: MemoryPage,
  parameters: {
    layout: 'fullscreen',
    nextjs: { appDirectory: true, navigation: { pathname: '/memory' } },
  },
};

export default meta;
type Story = StoryObj<typeof MemoryPage>;

const ROUTES = {
  'GET /api/agents/memories/repositories': { repositories: REPOSITORIES },
  'GET /api/agents/memories': listOf(
    ALL_MEMORIES.map((m) => ({
      ...m,
      agent_type_id: undefined,
      repository: 'github.com/example-org/platform',
    })),
  ),
};

export const Default: Story = { decorators: [dashboardPage(ROUTES)] };

/** One repository chosen. */
export const Repository: Story = {
  ...Default,
  parameters: {
    nextjs: {
      appDirectory: true,
      navigation: {
        pathname: '/memory',
        query: { repository: 'github.com/example-org/platform' },
      },
    },
  },
};

/** The form asks for the repository too. */
export const Add: Story = {
  ...Default,
  play: async ({ canvasElement }) => {
    const button = () => within(canvasElement).getByRole('button', { name: 'Add memory' });
    // It waits for the session, which says whether the reader may write.
    await waitFor(() => expect(button()).toBeEnabled());
    await userEvent.click(button());
  },
};

/** A person who may read the memories of repositories and not write them. */
export const ReadOnly: Story = {
  decorators: [
    dashboardPage({
      ...ROUTES,
      ...sessionRoutes(['agents:types:read', 'agents:memories:read']),
    }),
  ],
};

export const Empty: Story = {
  decorators: [dashboardPage({ 'GET /api/agents/memories/repositories': { repositories: [] } })],
};

export const NotLoaded: Story = {
  decorators: [
    dashboardPage({
      'GET /api/agents/memories/repositories': () =>
        Response.json({ message: 'the memories are not available right now' }, { status: 500 }),
    }),
  ],
};

/** Without the scope the page says so. */
export const Forbidden: Story = {
  decorators: [
    dashboardPage(
      { ...ROUTES, ...sessionRoutes(ALL_NAV_SCOPES.filter((s) => s !== 'agents:read')) },
      MemoryLayout,
    ),
  ],
};
