import type { Meta, StoryObj } from '@storybook/react';
import { dashboardPage } from '@keelgate/storybook/dashboard-frame';
import { OverviewTab, type OverviewData } from './overview-tab';
import { analyticsResponse } from './gateway-mock-data';
import { MODEL_ROWS, RECENT_USAGE } from './model-mock-data';
import type { AnalyticsBucket } from '../_types';

/** The Model Gateway landing page: traffic, spend, model health and recent requests. */
const meta: Meta<typeof OverviewTab> = {
  title: 'Pages/Models/Overview',
  component: OverviewTab,
  parameters: {
    layout: 'fullscreen',
    nextjs: { appDirectory: true, navigation: { pathname: '/model-gateway/overview' } },
  },
  decorators: [dashboardPage()],
};

export default meta;
type Story = StoryObj<typeof OverviewTab>;

const month = analyticsResponse('tenant', 30, 2_700);
const week = analyticsResponse('tenant', 7, 2_700);
const data: OverviewData = {
  timeZone: 'UTC',
  month: { buckets: month.buckets, costByModel: month.cost_by_model },
  week: { buckets: week.buckets, kpis: week.kpis },
};

/** The same data with every bucket changed, and the week's own figures recounted from them. */
function withBuckets(change: (b: AnalyticsBucket) => Partial<AnalyticsBucket>): OverviewData {
  const apply = (buckets: AnalyticsBucket[]) => buckets.map((b) => ({ ...b, ...change(b) }));
  const days = apply(week.buckets);
  const total = (of: (b: AnalyticsBucket) => number) => days.reduce((sum, b) => sum + of(b), 0);
  const requests = total((b) => b.requests);
  return {
    timeZone: 'UTC',
    month: { buckets: apply(month.buckets), costByModel: month.cost_by_model },
    week: {
      buckets: days,
      kpis: {
        ...week.kpis,
        total_requests: requests,
        error_rate: requests > 0 ? total((b) => b.failed_requests) / requests : 0,
      },
    },
  };
}

export const Default: Story = {
  args: { models: MODEL_ROWS, data, recentRecords: RECENT_USAGE },
};

/** A week in which more than one request in ten failed. */
export const Degraded: Story = {
  args: {
    models: MODEL_ROWS,
    data: withBuckets((b) => ({ failed_requests: Math.round(b.requests * 0.12) })),
    recentRecords: RECENT_USAGE,
  },
};

/** No request in the last seven days: one empty state in place of the figures. */
export const QuietWeek: Story = {
  args: {
    models: MODEL_ROWS,
    data: withBuckets(() => ({ requests: 0, failed_requests: 0 })),
    recentRecords: [],
  },
};

/** The 30 days did not load: the week stands alone, with no change to compare. */
export const MonthFailed: Story = {
  args: { models: MODEL_ROWS, data: { ...data, month: null }, recentRecords: RECENT_USAGE },
};

/** The week's own figures did not load: the latency says so. */
export const WeekFailed: Story = {
  args: { models: MODEL_ROWS, data: { ...data, week: null }, recentRecords: RECENT_USAGE },
};

export const LoadFailed: Story = {
  args: { models: MODEL_ROWS, data: null, recentRecords: [] },
};
