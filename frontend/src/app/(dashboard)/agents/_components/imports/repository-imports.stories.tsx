import type { Meta, StoryObj } from '@storybook/react';
import { expect, userEvent, within } from 'storybook/test';
import { dashboardPage, sessionRoutes } from '@keelgate/storybook/dashboard-frame';
import type { MockRoutes } from '@keelgate/storybook/mock-api';
import { PHONE } from '@keelgate/components/story-viewports';
import { AgentsShell } from '../agents-shell';
import {
  AGENT_ROWS,
  AGENT_TYPES,
  RAW_RUNS,
  RUN_ROWS,
  mockRunArgs,
  mockRunStats,
} from '../agents-mock-data';
import { mockInsightsResponse } from '../agents-insights-mock-data';
import {
  FULL_PREVIEW,
  IMPORT_PREVIEW,
  REFUSED_IMPORT,
  SYNCED_IMPORT,
  TAKEN_IMPORT,
  UNREADABLE_IMPORT,
} from './imports-mock-data';

const SCOPES = ['agents:types:read', 'agents:types:autonomous:write', 'agents:environments:read'];

const routes = (overrides: MockRoutes = {}): MockRoutes => ({
  ...sessionRoutes(SCOPES),
  'GET /api/agents/types/drafts': { data: [] },
  'GET /api/agent-defaults': { data: { repository_content: true } },
  'GET /api/agents/types': { data: AGENT_TYPES },
  'GET /api/agents/runs': { data: RAW_RUNS, next_cursor: null },
  'GET /api/agents/runs/stats': { data: mockRunStats(RUN_ROWS) },
  'GET /api/agents/insights': mockInsightsResponse('7d'),
  'GET /api/agents/repository-imports': { imports: [] },
  'GET /api/agents/connectors': {
    data: [{ name: 'github-acme', adapter: 'github_app', actions: [], baseline: [] }],
  },
  'GET /api/agents/environment-suggestions': { repositories: ['acme/agents', 'acme/shop'] },
  'GET /api/agents/repository-import-branches': { branches: ['live', 'main'], default: 'main' },
  'POST /api/agents/repository-import-preview': IMPORT_PREVIEW,
  'POST /api/agents/repository-imports': SYNCED_IMPORT,
  ...overrides,
});

/** The agents page with imports from repositories: choosing one, its preview, and the list. */
const meta: Meta<typeof AgentsShell> = {
  title: 'Pages/Agents/Import from repository',
  component: AgentsShell,
  parameters: {
    layout: 'fullscreen',
    nextjs: { appDirectory: true, navigation: { pathname: '/agents' } },
  },
  args: {
    initialAgentTypes: AGENT_ROWS,
    ...mockRunArgs(RUN_ROWS),
    initialError: null,
    initialInsights: mockInsightsResponse('7d'),
  },
};

export default meta;
type Story = StoryObj<typeof AgentsShell>;

const openDialog = async (canvasElement: HTMLElement) => {
  await userEvent.click(await within(canvasElement).findByRole('button', { name: /^Import/ }));
  const dialog = within(await within(document.body).findByRole('dialog'));
  await dialog.findByRole('option', { name: 'acme/agents' });
  return dialog;
};

const look = async (canvasElement: HTMLElement) => {
  const dialog = await openDialog(canvasElement);
  await userEvent.selectOptions(dialog.getByLabelText('Repository'), 'acme/agents');
  await userEvent.click(dialog.getByRole('button', { name: 'Look at the changes' }));
  return dialog;
};

export const Choose: Story = {
  decorators: [dashboardPage(routes())],
  play: async ({ canvasElement }) => {
    await openDialog(canvasElement);
  },
};

export const Preview: Story = {
  decorators: [dashboardPage(routes())],
  play: async ({ canvasElement }) => {
    const dialog = await look(canvasElement);
    await dialog.findByText('Product owner');
    await expect(dialog.getByRole('button', { name: 'Import' })).toBeDisabled();
  },
};

export const PreviewPhone: Story = { ...Preview, ...PHONE };

/** Many items: they are folded by kind, and the choices need no scrolling. */
export const PreviewMany: Story = {
  decorators: [
    dashboardPage(routes({ 'POST /api/agents/repository-import-preview': FULL_PREVIEW })),
  ],
  play: async ({ canvasElement }) => {
    const dialog = await look(canvasElement);
    await dialog.findByRole('checkbox', { name: /Replace the 15 items/ });
  },
};

export const PreviewManyPhone: Story = { ...PreviewMany, ...PHONE };

/** The server went away while it imported: the dialog says so beside the button. */
export const ImportFailed: Story = {
  decorators: [
    dashboardPage(
      routes({
        'POST /api/agents/repository-import-preview': FULL_PREVIEW,
        'POST /api/agents/repository-imports': () => new Response('<html></html>', { status: 503 }),
      }),
    ),
  ],
  play: async ({ canvasElement }) => {
    const dialog = await look(canvasElement);
    await userEvent.click(await dialog.findByRole('checkbox', { name: /Replace the 15 items/ }));
    await userEvent.click(dialog.getByRole('button', { name: 'Import' }));
    await dialog.findByRole('alert');
  },
};

/** The repository has no keelgate.yml. */
export const NotFound: Story = {
  decorators: [
    dashboardPage(
      routes({
        'POST /api/agents/repository-import-preview': () =>
          new Response(
            JSON.stringify({
              code: 'keelgate_file_not_found',
              message: 'the repository has no keelgate.yml at its root',
            }),
            { status: 422, headers: { 'Content-Type': 'application/json' } },
          ),
      }),
    ),
  ],
  play: async ({ canvasElement }) => {
    const dialog = await look(canvasElement);
    await dialog.findByText(/no keelgate.yml/, { selector: '[role="alert"] *, [role="alert"]' });
  },
};

const openList = async (canvasElement: HTMLElement) => {
  await userEvent.click(
    await within(canvasElement).findByRole('button', { name: /^Repositories/ }),
  );
};

export const Repositories: Story = {
  decorators: [
    dashboardPage(
      routes({
        'GET /api/agents/repository-imports': {
          imports: [TAKEN_IMPORT, REFUSED_IMPORT, UNREADABLE_IMPORT],
        },
      }),
    ),
  ],
  play: async ({ canvasElement }) => {
    await openList(canvasElement);
    await within(canvasElement).findByText('acme/agents');
  },
};

export const RepositoriesPhone: Story = { ...Repositories, ...PHONE };

export const Disconnect: Story = {
  decorators: [
    dashboardPage(routes({ 'GET /api/agents/repository-imports': { imports: [SYNCED_IMPORT] } })),
  ],
  play: async ({ canvasElement }) => {
    await openList(canvasElement);
    await userEvent.click(await within(canvasElement).findByRole('button', { name: 'Disconnect' }));
    await within(document.body).findByRole('dialog');
  },
};
