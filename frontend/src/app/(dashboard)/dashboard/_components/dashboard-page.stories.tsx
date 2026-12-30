import type { Meta, StoryObj } from '@storybook/react';
import { userEvent, within } from 'storybook/test';
import { PHONE, TABLET } from '@keelgate/components/story-viewports';
import { dashboardPage, sessionRoutes } from '@keelgate/storybook/dashboard-frame';
import { PREFERENCE_DEFAULTS } from '../../_preferences/preferences.schema';
import { buildRuns, runsRoutes } from '../../runs/_components/runs-mock-data';
import { WAITING_OWNERS, waitingOf } from '../../memory/_components/memory-mock-data';
import { WIDGETS } from '../_lib/widgets';
import {
  mockInsightsResponse,
  withoutBudgets,
} from '../../agents/_components/agents-insights-mock-data';
import {
  dashboardRoutes,
  failingDashboardRoutes,
  quietDashboardRoutes,
} from './dashboard-mock-data';
import { DashboardPage } from './dashboard-page';

/** The page the console opens on, made of the widgets a person chose. */
const meta: Meta<typeof DashboardPage> = {
  title: 'Pages/Dashboard',
  component: DashboardPage,
  parameters: {
    layout: 'fullscreen',
    nextjs: { appDirectory: true, navigation: { pathname: '/dashboard' } },
  },
};

export default meta;
type Story = StoryObj<typeof DashboardPage>;

const withWidgets = (widgets: { id: string; size: 'half' | 'full' }[]) => ({
  ...PREFERENCE_DEFAULTS,
  dashboard: { ...PREFERENCE_DEFAULTS.dashboard, period: '30d' as const, widgets },
});

const customize: NonNullable<Story['play']> = async ({ canvasElement }) => {
  await userEvent.click(await within(canvasElement).findByRole('button', { name: 'Customize' }));
};

const frame = [dashboardPage(dashboardRoutes())];

export const Default: Story = { decorators: frame };

/** Memory proposals wait for a decision: one line of "Needs attention", and in the top bar. */
export const ProposalsWait: Story = {
  decorators: [
    dashboardPage({
      ...dashboardRoutes(),
      'GET /api/agents/memories/waiting': waitingOf(WAITING_OWNERS),
    }),
  ],
};

/** The sidebar folded to its rail: the button that unfolds it stands beside the logo. */
export const FoldedSidebar: Story = {
  decorators: [
    dashboardPage(dashboardRoutes(), undefined, {
      ...PREFERENCE_DEFAULTS,
      sidebar: { ...PREFERENCE_DEFAULTS.sidebar, collapsed: true },
    }),
  ],
};

const operations = {
  ...PREFERENCE_DEFAULTS,
  dashboard: { ...PREFERENCE_DEFAULTS.dashboard, preset: 'operations' as const },
};

/** The arrangement for who keeps the platform running. */
export const Operations: Story = {
  decorators: [dashboardPage(dashboardRoutes(), undefined, operations)],
};

/** Every figure of the arrangement for operators fails to load. */
export const OperationsLoadError: Story = {
  decorators: [dashboardPage(failingDashboardRoutes(), undefined, operations)],
};

/** A new install: nothing ran, waits or was called yet. */
export const OperationsQuiet: Story = {
  decorators: [dashboardPage(quietDashboardRoutes(), undefined, operations)],
};

/** A person who arranged their own dashboard before there were new widgets is told once. */
export const ToldOfNewWidgets: Story = {
  decorators: [
    dashboardPage(
      dashboardRoutes(),
      undefined,
      withWidgets([
        { id: 'overview', size: 'full' },
        { id: 'recent', size: 'half' },
        { id: 'results', size: 'half' },
      ]),
    ),
  ],
};

/** The widgets can be moved, resized, removed and added. */
export const Customizing: Story = { decorators: frame, play: customize };

/** Every widget there is, over 30 days. */
export const EveryWidget: Story = {
  decorators: [
    dashboardPage(
      dashboardRoutes(),
      undefined,
      withWidgets(WIDGETS.map(({ id, size }) => ({ id, size }))),
    ),
  ],
};

/** No monthly limit of their own, but the weekly pool of their team is used up. */
export const LimitOfTheTeam: Story = {
  decorators: [
    dashboardPage(
      {
        ...dashboardRoutes(),
        'GET /api/usage/budget': {
          monthly_budget_usd: 0,
          current_spend_usd: 0,
          spend_limit_reached: true,
          has_limit: true,
          ceilings: [
            {
              scope: 'role_pool',
              id: 'engineering',
              window: 'weekly',
              limit_usd: 200,
              spend_usd: 200.4,
              reached: true,
            },
            {
              scope: 'tenant',
              id: 'acme',
              window: 'monthly',
              limit_usd: 5_000,
              spend_usd: 1_912.5,
              reached: false,
            },
          ],
        },
      },
      undefined,
      withWidgets([
        { id: 'my-usage', size: 'half' },
        { id: 'spend', size: 'half' },
      ]),
    ),
  ],
};

/** The gateway cannot read the limits: My usage says so, and not that none applies. */
export const LimitsNotLoaded: Story = {
  decorators: [
    dashboardPage(
      {
        ...dashboardRoutes(),
        'GET /api/usage/budget': () =>
          new Response(JSON.stringify({ code: 'upstream_error', message: 'budget_unknown' }), {
            status: 502,
          }),
      },
      undefined,
      withWidgets([
        { id: 'my-usage', size: 'half' },
        { id: 'spend', size: 'half' },
      ]),
    ),
  ],
};

/** The gateway cannot read the budgets of the agents: the two widgets that need them say so. */
export const AgentBudgetsNotLoaded: Story = {
  decorators: [
    dashboardPage(
      {
        ...dashboardRoutes(),
        'GET /api/agents/insights': withoutBudgets(mockInsightsResponse('30d')),
      },
      undefined,
      withWidgets([
        { id: 'budgets', size: 'half' },
        { id: 'attention', size: 'half' },
      ]),
    ),
  ],
};

/** More runs wait for a reply than Needs attention reads: it says so and leads to them. */
export const ManyWait: Story = {
  decorators: [
    dashboardPage(
      {
        ...dashboardRoutes(),
        ...runsRoutes(
          buildRuns({ runs: 60 }).map((run) => ({
            ...run,
            state: 'idle' as const,
            completed_at: null,
          })),
        ),
      },
      undefined,
      withWidgets([
        { id: 'overview', size: 'full' },
        { id: 'attention', size: 'half' },
        { id: 'triggers', size: 'half' },
        { id: 'run-trend', size: 'full' },
      ]),
    ),
  ],
};

/** A person who removed everything. */
export const Empty: Story = {
  decorators: [dashboardPage(dashboardRoutes(), undefined, withWidgets([]))],
};

/** A person who may read runs and nothing else. */
export const FewScopes: Story = {
  decorators: [dashboardPage({ ...dashboardRoutes(), ...sessionRoutes([]) })],
};

/** Nothing loads: each widget says so and offers to try again. */
export const LoadError: Story = {
  decorators: [dashboardPage(failingDashboardRoutes())],
};

export const Phone: Story = { ...PHONE, decorators: frame };
export const Tablet: Story = { ...TABLET, decorators: frame };
export const CustomizingPhone: Story = { ...PHONE, decorators: frame, play: customize };
