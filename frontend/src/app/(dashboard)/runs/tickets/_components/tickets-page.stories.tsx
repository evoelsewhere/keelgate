import type { Meta, StoryObj } from '@storybook/react';
import { userEvent, within } from 'storybook/test';
import { PHONE, TABLET } from '@keelgate/components/story-viewports';
import { dashboardPage } from '@keelgate/storybook/dashboard-frame';
import { buildTickets, ticketsRoutes, withoutStages } from './tickets-mock-data';
import { TicketsPage } from './tickets-page';

/** Each issue and pull request with runs: where it is, whom it waits for and what it cost. */
const meta: Meta<typeof TicketsPage> = {
  title: 'Pages/Tickets',
  component: TicketsPage,
  parameters: {
    layout: 'fullscreen',
    nextjs: { appDirectory: true, navigation: { pathname: '/runs/tickets' } },
  },
};

export default meta;
type Story = StoryObj<typeof TicketsPage>;

/** Those that wait for a person first, one that waits in the queue, and one whose stage is not known. */
export const Default: Story = {
  decorators: [dashboardPage(ticketsRoutes(buildTickets()))],
};

/** The first line is open: its issue and pull request, each with its own stage, and its runs in order. */
export const Open: Story = {
  ...Default,
  play: async ({ canvasElement }) => {
    const button = await within(canvasElement).findByRole('button', {
      name: /^Open Retry a failed/,
    });
    await userEvent.click(button);
  },
};

/** No prefix is set, so no stage is shown. */
export const NoStages: Story = {
  decorators: [dashboardPage(ticketsRoutes(withoutStages(buildTickets()), { stage_prefix: '' }))],
};

/** The setting that names the stages, with its suggestion. */
export const StagesDialog: Story = {
  ...NoStages,
  play: async ({ canvasElement }) => {
    await userEvent.click(await within(canvasElement).findByRole('button', { name: 'Stages' }));
  },
};

/** More tickets than one page holds. */
export const Pages: Story = {
  decorators: [dashboardPage(ticketsRoutes(buildTickets(), {}, true))],
};

export const Empty: Story = {
  decorators: [dashboardPage(ticketsRoutes([], { stage_prefix: '' }))],
};

export const NotLoaded: Story = {
  decorators: [
    dashboardPage({
      'GET /api/agents/runs/tickets': () =>
        new Response(JSON.stringify({ message: 'failed to list the tickets' }), { status: 500 }),
    }),
  ],
};

export const OpenPhone: Story = { ...Open, ...PHONE };

export const OpenTablet: Story = { ...Open, ...TABLET };
