import type { Meta, StoryObj } from '@storybook/react';
import { userEvent, within } from 'storybook/test';
import { dashboardPage } from '@keelgate/storybook/dashboard-frame';
import type { MockRoutes } from '@keelgate/storybook/mock-api';
import type { AnalyticsDays } from '../_types';
import { MyUsageShell } from '../my-usage/_components/my-usage-shell';
import {
  BUDGET_STATUS,
  BUDGET_STATUS_REACHED,
  MY_USAGE_7D,
  PATS,
  analyticsResponse,
  emptyAnalytics,
} from './gateway-mock-data';

/** Answers the period and key filter changes the page refetches on. */
const routes = (empty: boolean): MockRoutes => ({
  'GET /api/analytics/me': ({ url }: { url: URL }) => {
    const days = Number(url.searchParams.get('days') ?? 30) as AnalyticsDays;
    return empty ? emptyAnalytics('personal', days) : analyticsResponse('personal', days, 380);
  },
  // Runs an integration started for the viewer: a dozen, or none in an empty period.
  'GET /api/agents/runs': {
    data: empty ? [] : Array.from({ length: 12 }, (_, i) => ({ id: `run-${i}` })),
    next_cursor: null,
  },
  'PUT /api/preferences': {},
});

/** Personal usage: budget ceilings above spend, tokens, requests and latency charts. */
const meta: Meta<typeof MyUsageShell> = {
  title: 'Pages/Models/My usage',
  component: MyUsageShell,
  parameters: {
    layout: 'fullscreen',
    nextjs: { appDirectory: true, navigation: { pathname: '/model-gateway/my-usage' } },
  },
};

export default meta;
type Story = StoryObj<typeof MyUsageShell>;

const page = dashboardPage(routes(false));
const emptyPage = dashboardPage(routes(true));

const populated = {
  initialData: MY_USAGE_7D,
  initialError: null,
  pats: PATS,
  initialBudget: BUDGET_STATUS,
};

/** With the count of runs integrations started for the viewer, above the charts. */
export const Default: Story = { args: populated, decorators: [page] };

/** More runs than one read counts: the figure says so with a plus. */
export const StartedForMeOverLimit: Story = {
  args: populated,
  decorators: [
    dashboardPage({
      ...routes(false),
      'GET /api/agents/runs': {
        data: Array.from({ length: 200 }, (_, i) => ({ id: `run-${i}` })),
        next_cursor: 'c200',
      },
    }),
  ],
};

export const NoBudget: Story = {
  decorators: [page],
  args: { ...populated, initialBudget: null },
};

export const BudgetReached: Story = {
  decorators: [page],
  args: { ...populated, initialBudget: BUDGET_STATUS_REACHED },
};

/** A period with no traffic: one empty state in place of the figures and charts. */
export const EmptyPeriod: Story = {
  args: { ...populated, initialData: emptyAnalytics('personal', 7) },
  decorators: [emptyPage],
};

export const NoKeys: Story = {
  decorators: [page],
  args: { ...populated, pats: [] },
};

export const LoadFailed: Story = {
  decorators: [page],
  args: {
    ...populated,
    initialData: null,
    initialError: 'Failed to reach inference gateway',
    initialBudget: null,
  },
};

/** A key with a very long name, in the filter. */
export const LongKeyName: Story = {
  decorators: [page],
  args: {
    ...populated,
    pats: [
      { ...PATS[0]!, name: 'nightly-regression-suite-ci-runner-production-eu-west-1-key-0042' },
      ...PATS.slice(1),
    ],
  },
};

/** The first load is under way: the budget stays, the figures and charts are placeholders. */
export const Loading: Story = {
  decorators: [
    dashboardPage({
      ...routes(false),
      // The refetch the play function starts never answers.
      'GET /api/analytics/me': () => new Promise(() => {}),
    }),
  ],
  args: { ...populated, initialData: null, initialError: 'Failed to reach inference gateway' },
  play: async ({ canvasElement }) => {
    await userEvent.click(await within(canvasElement).findByRole('button', { name: '30d' }));
  },
};
