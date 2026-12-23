import type { Meta, StoryObj } from '@storybook/react';
import { dashboardPage } from '@keelgate/storybook/dashboard-frame';
import type { MockRoutes } from '@keelgate/storybook/mock-api';
import { PHONE } from '@keelgate/components/story-viewports';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { GithubCreated } from './github-created';
import { GithubInstalled } from './github-installed';
import { CONNECTING_GITHUB, SETUPS, failure } from './integrations-mock-data';

const SETUP = SETUPS[0]!;
const never = () => new Promise<Response>(() => {});

/** The two pages GitHub returns to while a GitHub App is being connected. */
const meta: Meta = {
  title: 'Pages/Integrations/GitHub return',
  parameters: { layout: 'fullscreen' },
};

export default meta;
type Story = StoryObj;

function created(routes: MockRoutes, query: Record<string, string>): Story {
  return {
    parameters: {
      nextjs: {
        appDirectory: true,
        navigation: { pathname: APP_ROUTES.integrations.githubCreated, query },
      },
    },
    decorators: [dashboardPage(routes)],
    render: () => <GithubCreated />,
  };
}

function installed(finish: unknown, extra: MockRoutes = {}): Story {
  return {
    parameters: {
      nextjs: {
        appDirectory: true,
        navigation: { pathname: APP_ROUTES.integrations.githubInstalled(SETUP.id) },
      },
    },
    decorators: [
      dashboardPage({
        'POST /api/integrations/github/setups/:id/finish': finish,
        'GET /api/integrations/setups': { data: { setups: SETUPS } },
        ...extra,
      }),
    ],
    render: () => <GithubInstalled id={SETUP.id} />,
  };
}

const RETURNED = { code: 'code', state: 'state' };

export const Saving: Story = created(
  { 'POST /api/integrations/github/setups/exchange': never },
  RETURNED,
);

export const SetupNotValid: Story = created(
  { 'POST /api/integrations/github/setups/exchange': () => failure(404) },
  RETURNED,
);

export const Checking: Story = installed(never);

/** An owner of the organization has not approved the installation yet. */
export const Waiting: Story = installed({ data: { status: 'waiting' } });

export const Connecting: Story = installed(
  { data: { status: 'connected', integration: CONNECTING_GITHUB.integration } },
  { 'GET /api/integrations/:name': never },
);

export const Refused: Story = installed(() => failure(502));

export const WaitingPhone: Story = {
  ...Waiting,
  globals: PHONE.globals,
  parameters: { ...Waiting.parameters, ...PHONE.parameters },
};
