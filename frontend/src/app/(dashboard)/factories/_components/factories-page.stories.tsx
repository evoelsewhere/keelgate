import type { Meta, StoryObj } from '@storybook/react';
import { userEvent, within } from 'storybook/test';
import { ALL_NAV_SCOPES, dashboardPage, sessionRoutes } from '@keelgate/storybook/dashboard-frame';
import { PHONE } from '@keelgate/components/story-viewports';
import type { Factory, FactoryActivity } from '@keelgate/shared/api';
import FactoriesLayout from '../layout';
import { FactoriesPage } from './factories-page';
import {
  ALERT_DESK,
  BROKEN,
  DESK,
  GENERAL,
  SUPPORT,
  DESK_ACTIVITY,
  NO_ACTIVITY,
  RELEASE_NOTES,
  factoryRoutes,
  triggerOf,
  DESK_TRIGGERS,
} from './factories-mock-data';

/** The page of factories: the figures of the last 7 days, then a row for each with its team and what it did. */
const meta: Meta<typeof FactoriesPage> = {
  title: 'Pages/Factories/List',
  component: FactoriesPage,
  parameters: {
    layout: 'fullscreen',
    nextjs: { appDirectory: true, navigation: { pathname: '/factories' } },
  },
};

export default meta;
type Story = StoryObj<typeof FactoriesPage>;

const several: [Factory, FactoryActivity][] = [
  [DESK, DESK_ACTIVITY()],
  [RELEASE_NOTES, { ...NO_ACTIVITY(RELEASE_NOTES), runs: 1, cost_usd: 0.84 }],
  [ALERT_DESK, NO_ACTIVITY(ALERT_DESK)],
  [BROKEN, { ...DESK_ACTIVITY(), tickets: [], runs: 2000, capped: true, cost_usd: 212.4 }],
  [SUPPORT, { ...NO_ACTIVITY(SUPPORT), runs: 12, cost_usd: 1.84 }],
  [GENERAL, NO_ACTIVITY(GENERAL)],
];

export const Several: Story = {
  decorators: [
    dashboardPage(
      factoryRoutes(several, {
        triggers: [...DESK_TRIGGERS, triggerOf('tag-pushed', 'writer', { enabled: false })],
      }),
    ),
  ],
};

export const NewFactory: Story = {
  ...Several,
  play: async ({ canvasElement }) => {
    await userEvent.click(
      await within(canvasElement).findByRole('button', { name: 'New factory' }),
    );
    await within(document.body).findByRole('dialog');
  },
};

export const SeveralPhone: Story = { ...Several, ...PHONE };

export const Empty: Story = { decorators: [dashboardPage(factoryRoutes([]))] };

/** Who may only read sees the page, and why the import is not theirs. */
export const EmptyReadOnly: Story = {
  decorators: [dashboardPage({ ...sessionRoutes(['agents:types:read']), ...factoryRoutes([]) })],
};

export const Loading: Story = {
  decorators: [
    dashboardPage({
      ...factoryRoutes([]),
      'GET /api/agents/factories': () => new Promise(() => {}),
    }),
  ],
};

export const NotLoaded: Story = {
  decorators: [
    dashboardPage({
      ...factoryRoutes([]),
      'GET /api/agents/factories': () =>
        new Response(JSON.stringify({ message: 'the agents service did not answer' }), {
          status: 503,
          headers: { 'Content-Type': 'application/json' },
        }),
    }),
  ],
};

/** The figures of one factory cannot be read. The row stays. */
export const NoFigures: Story = {
  decorators: [
    dashboardPage({
      ...factoryRoutes([[DESK, DESK_ACTIVITY()]]),
      [`GET /api/agents/factories/${DESK.id}/activity`]: () => new Response('{}', { status: 500 }),
    }),
  ],
};

export const NoRights: Story = {
  decorators: [
    dashboardPage(
      {
        ...sessionRoutes(ALL_NAV_SCOPES.filter((s) => !s.startsWith('agents:'))),
        ...factoryRoutes([]),
      },
      FactoriesLayout,
    ),
  ],
};
