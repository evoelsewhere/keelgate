import type { Meta, StoryObj } from '@storybook/react';
import { expect, userEvent, waitFor, within } from 'storybook/test';
import { ALL_NAV_SCOPES, dashboardPage, sessionRoutes } from '@keelgate/storybook/dashboard-frame';
import MemoryLayout from '../layout';
import { MODELS_CATALOGUE } from '../../agents/_components/agents-mock-data';
import { ALL_MEMORIES, DREAMS, DREAMS_OFF, IN_USE, REPOSITORIES, listOf } from './memory-mock-data';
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
  'GET /api/agents/memories/dreams': DREAMS_OFF,
  'GET /api/models': { data: MODELS_CATALOGUE },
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

/** A repository on a host that runs know nothing of: its memories were written before the form refused it. */
export const OnAnotherHost: Story = {
  decorators: [
    dashboardPage({
      ...ROUTES,
      'GET /api/agents/memories': {
        ...listOf(
          IN_USE.map((m) => ({
            ...m,
            agent_type_id: undefined,
            repository: 'gitlab.example.com/tools/release-notes',
            runs: 0,
            helped: 0,
          })),
        ),
        reaches_runs: false,
      },
    }),
  ],
  parameters: {
    nextjs: {
      appDirectory: true,
      navigation: {
        pathname: '/memory',
        query: { repository: 'gitlab.example.com/tools/release-notes' },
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

/** The nightly tidying is on: its settings, and what the latest nights left. */
export const TidyingOn: Story = {
  decorators: [dashboardPage({ ...ROUTES, 'GET /api/agents/memories/dreams': DREAMS })],
};

/** The settings of the tidying, with the hour in the reader's time zone. */
export const TidyingSettings: Story = {
  ...TidyingOn,
  play: async ({ canvasElement }) => {
    await userEvent.click(await within(canvasElement).findByRole('button', { name: 'Change' }));
  },
};

/** The tidying could not be read; the repositories are there. */
export const TidyingNotLoaded: Story = {
  decorators: [
    dashboardPage({
      ...ROUTES,
      'GET /api/agents/memories/dreams': () =>
        Response.json({ message: 'the memories are not available right now' }, { status: 500 }),
    }),
  ],
};

/** A person who may read the memories of repositories and not write them. */
export const ReadOnly: Story = {
  decorators: [
    dashboardPage({
      ...ROUTES,
      'GET /api/agents/memories/dreams': { ...DREAMS, can_write: false },
      ...sessionRoutes(['agents:types:read', 'agents:memories:read']),
    }),
  ],
};

export const Empty: Story = {
  decorators: [
    dashboardPage({ ...ROUTES, 'GET /api/agents/memories/repositories': { repositories: [] } }),
  ],
};

export const NotLoaded: Story = {
  decorators: [
    dashboardPage({
      ...ROUTES,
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
