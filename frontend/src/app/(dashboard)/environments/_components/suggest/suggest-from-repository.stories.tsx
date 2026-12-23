import type { Meta, StoryObj } from '@storybook/react';
import { userEvent, within } from 'storybook/test';
import { dashboardPage, sessionRoutes } from '@keelgate/storybook/dashboard-frame';
import { SuggestFromRepository } from './suggest-from-repository';
import { SUGGESTION } from '../services-mock-data';

/** The suggestions of the wizard, with a mock repository list and answer. */
const meta: Meta<typeof SuggestFromRepository> = {
  title: 'Pages/Suggest from a repository',
  component: SuggestFromRepository,
  parameters: {
    layout: 'fullscreen',
    nextjs: { appDirectory: true, navigation: { pathname: '/environments' } },
  },
  decorators: [
    dashboardPage({
      ...sessionRoutes(['agents:environments:write']),
      'GET /api/agents/connectors': {
        data: [{ name: 'github-acme', adapter: 'github_app', actions: [], baseline: [] }],
      },
      'GET /api/agents/environment-suggestions': {
        repositories: ['acme/shop', 'acme/billing'],
      },
      'POST /api/agents/environment-suggestions': SUGGESTION,
    }),
  ],
  args: { onApply: () => {} },
};

export default meta;
type Story = StoryObj<typeof SuggestFromRepository>;

const open = async (canvasElement: HTMLElement) => {
  await userEvent.click(
    await within(canvasElement).findByRole('button', { name: /Suggest from a repository/ }),
  );
  return within(await within(document.body).findByRole('dialog'));
};

export const Choose: Story = {
  play: async ({ canvasElement }) => {
    await open(canvasElement);
  },
};

export const Suggested: Story = {
  play: async ({ canvasElement }) => {
    const dialog = await open(canvasElement);
    await dialog.findByRole('option', { name: 'acme/shop' });
    await userEvent.selectOptions(dialog.getByLabelText('Repository'), 'acme/shop');
    await userEvent.click(dialog.getByRole('button', { name: 'Read' }));
    await dialog.findByText('Suggested');
  },
};
