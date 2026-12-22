import type { Meta, StoryObj } from '@storybook/react';
import { userEvent, within } from 'storybook/test';
import { ALL_NAV_SCOPES, dashboardPage, sessionRoutes } from '@keelgate/storybook/dashboard-frame';
import type { MockRoutes } from '@keelgate/storybook/mock-api';
import { PrincipalUsageView } from '../analytics/principals/[id]/_components/principal-usage-view';
import { analyticsResponse, emptyAnalytics } from './gateway-mock-data';

const routes: MockRoutes = {
  ...sessionRoutes([...ALL_NAV_SCOPES, 'platform:analytics:read']),
  'PUT /api/preferences': {},
};

/** One caller's usage, reached from the Callers tab of Analytics. */
const meta: Meta<typeof PrincipalUsageView> = {
  title: 'Pages/Models/Principal usage',
  component: PrincipalUsageView,
  parameters: {
    layout: 'fullscreen',
    nextjs: {
      appDirectory: true,
      navigation: { pathname: '/model-gateway/analytics/principals/usr_9c41d2' },
    },
  },
  args: {
    principalId: 'usr_9c41d2',
    displayName: 'Priya Nair',
    email: 'priya.nair@keelgate.example',
    initialData: analyticsResponse('tenant', 30, 58),
    initialError: null,
    notFound: false,
  },
};

export default meta;
type Story = StoryObj<typeof PrincipalUsageView>;

/** Each story frames the page once; a second frame would nest inside it. */
const page = [dashboardPage(routes)];

export const Default: Story = { decorators: page };

/** An agent is named from its principal id and has no email. */
export const Agent: Story = {
  decorators: page,
  args: {
    principalId: 'agent:tenant-8f3a21/code-reviewer',
    displayName: null,
    email: null,
  },
};

export const EmptyPeriod: Story = {
  decorators: page,
  args: { initialData: emptyAnalytics('tenant', 30) },
};

export const LoadFailed: Story = {
  decorators: page,
  args: { initialData: null, initialError: 'Failed to reach inference gateway' },
};

/** The first load is under way. */
export const Loading: Story = {
  decorators: [
    dashboardPage({
      ...routes,
      // The retry the play function starts never answers.
      'GET /api/analytics/principals/:id': () => new Promise(() => {}),
    }),
  ],
  args: { initialData: null, initialError: 'Failed to reach inference gateway' },
  play: async ({ canvasElement }) => {
    await userEvent.click(await within(canvasElement).findByRole('button', { name: 'Try again' }));
  },
};

export const NotFound: Story = {
  decorators: page,
  args: { notFound: true, principalId: 'usr_unknown' },
};
