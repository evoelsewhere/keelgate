import type { Meta, StoryObj } from '@storybook/react';
import { dashboardPage } from '@keelgate/storybook/dashboard-frame';
import { PHONE } from '@keelgate/components/story-viewports';
import { SetupSteps } from './setup-steps';

/** The open steps of a new install, above the dashboard. */
const meta: Meta<typeof SetupSteps> = {
  title: 'Pages/Dashboard/Setup steps',
  component: SetupSteps,
  parameters: {
    layout: 'fullscreen',
    nextjs: { appDirectory: true, navigation: { pathname: '/dashboard' } },
  },
  decorators: [
    dashboardPage({
      'GET /api/catalog/providers': { data: [], api_authoring: true },
      'GET /api/integrations': { data: { integrations: [], apiAuthoring: true } },
      'GET /api/agents/types': { data: [] },
      'GET /api/policy/roles': { data: { roles: [] } },
    }),
  ],
};

export default meta;
type Story = StoryObj<typeof SetupSteps>;

export const Open: Story = {};
export const Phone: Story = { globals: PHONE };
