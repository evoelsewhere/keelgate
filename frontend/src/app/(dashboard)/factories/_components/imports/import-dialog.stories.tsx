import type { Meta, StoryObj } from '@storybook/react';
import { expect, userEvent, within } from 'storybook/test';
import { dashboardPage } from '@keelgate/storybook/dashboard-frame';
import type { MockRoutes } from '@keelgate/storybook/mock-api';
import { PHONE } from '@keelgate/components/story-viewports';
import { FactoriesPage } from '../factories-page';
import { DESK } from '../factories-mock-data';
import { FULL_PREVIEW, IMPORT_PREVIEW } from './imports-mock-data';

const routes = (overrides: MockRoutes = {}): MockRoutes => ({
  'GET /api/agents/factories': { factories: [] },
  'GET /api/triggers': { data: { triggers: [], stats: null } },
  'GET /api/agents/connectors': {
    data: [{ name: 'github-example-org', adapter: 'github_app', actions: [], baseline: [] }],
  },
  'GET /api/agents/environment-suggestions': {
    repositories: ['example-org/agents', 'example-org/shop'],
  },
  'GET /api/agents/repository-import-branches': { branches: ['live', 'main'], default: 'main' },
  'POST /api/agents/repository-import-preview': IMPORT_PREVIEW,
  'POST /api/agents/repository-imports': DESK.import,
  ...overrides,
});

/** The import of a factory: choosing its repository, and what it would bring. */
const meta: Meta<typeof FactoriesPage> = {
  title: 'Pages/Factories/Import',
  component: FactoriesPage,
  parameters: {
    layout: 'fullscreen',
    nextjs: { appDirectory: true, navigation: { pathname: '/factories' } },
  },
};

export default meta;
type Story = StoryObj<typeof FactoriesPage>;

const openDialog = async (canvasElement: HTMLElement) => {
  await userEvent.click(await within(canvasElement).findByRole('button', { name: 'Import' }));
  const dialog = within(await within(document.body).findByRole('dialog'));
  await dialog.findByRole('option', { name: 'example-org/agents' });
  return dialog;
};

const look = async (canvasElement: HTMLElement) => {
  const dialog = await openDialog(canvasElement);
  await userEvent.selectOptions(dialog.getByLabelText('Repository'), 'example-org/agents');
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

/** The repository is a factory already: the dialog leads to it. */
export const Known: Story = {
  decorators: [
    dashboardPage(
      routes({
        'POST /api/agents/repository-import-preview': { ...IMPORT_PREVIEW, import_id: DESK.id },
      }),
    ),
  ],
  play: async ({ canvasElement }) => {
    const dialog = await look(canvasElement);
    await dialog.findByRole('link', { name: 'Open it' });
  },
};

/** While it is written the dialog cannot be left. */
export const Importing: Story = {
  decorators: [
    dashboardPage(
      routes({ 'POST /api/agents/repository-imports': () => new Promise<never>(() => {}) }),
    ),
  ],
  play: async ({ canvasElement }) => {
    const dialog = await look(canvasElement);
    await userEvent.click(await dialog.findByRole('checkbox', { name: /Replace the item/ }));
    await userEvent.click(dialog.getByRole('button', { name: 'Import' }));
    await expect(dialog.getByRole('button', { name: 'Cancel' })).toBeDisabled();
  },
};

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
