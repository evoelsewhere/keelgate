import type { Meta, StoryObj } from '@storybook/react';
import { userEvent, within } from 'storybook/test';
import { ALL_NAV_SCOPES, dashboardPage, sessionRoutes } from '@keelgate/storybook/dashboard-frame';
import type { MockRoutes } from '@keelgate/storybook/mock-api';
import type { AnalyticsDays, AnalyticsResponse } from '../_types';
import { AnalyticsShell } from '../analytics/_components/analytics-shell';
import { MODEL_ROWS } from './model-mock-data';
import {
  EMPTY_PRINCIPALS_PAGE,
  PRINCIPALS_PAGE,
  STARTED_BY_PEOPLE,
  PRINCIPAL_ROWS,
  TENANT_ANALYTICS_7D,
  analyticsResponse,
  emptyAnalytics,
} from './gateway-mock-data';

const routes = (empty: boolean): MockRoutes => ({
  ...sessionRoutes([...ALL_NAV_SCOPES, 'platform:analytics:read']),
  'GET /api/analytics': ({ url }: { url: URL }) => {
    const days = Number(url.searchParams.get('days') ?? 30) as AnalyticsDays;
    return empty ? emptyAnalytics('tenant', days) : analyticsResponse('tenant', days, 12_800);
  },
  'GET /api/analytics/principals': empty ? EMPTY_PRINCIPALS_PAGE : PRINCIPALS_PAGE,
  'GET /api/analytics/started-by': { data: { people: empty ? [] : STARTED_BY_PEOPLE } },
  'PUT /api/preferences': {},
});

/** Tenant-wide analytics with an Overview of charts and a per-principal usage table. */
const meta: Meta<typeof AnalyticsShell> = {
  title: 'Pages/Models/Analytics',
  component: AnalyticsShell,
  parameters: {
    layout: 'fullscreen',
    nextjs: { appDirectory: true, navigation: { pathname: '/model-gateway/analytics' } },
  },
};

export default meta;
type Story = StoryObj<typeof AnalyticsShell>;

const page = dashboardPage(routes(false));
const emptyPage = dashboardPage(routes(true));

const populated = {
  initialData: TENANT_ANALYTICS_7D,
  initialError: null,
  models: MODEL_ROWS,
};

export const Overview: Story = { args: populated, decorators: [page] };

export const Principals: Story = {
  decorators: [page],
  args: { ...populated, initialTab: 'principals' },
};

/** The route adds people without a request in the period, with an empty time of the last one. */
export const PeopleWithoutRequests: Story = {
  decorators: [
    dashboardPage({
      ...routes(false),
      'GET /api/analytics/principals': {
        ...PRINCIPALS_PAGE,
        data: [
          ...PRINCIPAL_ROWS.slice(0, 3),
          {
            ...PRINCIPAL_ROWS[3]!,
            principal_id: 'usr_0a1b2c',
            email: 'robin@example.test',
            display_name: 'Robin Example',
            request_count: 0,
            total_tokens: 0,
            prompt_tokens: 0,
            completion_tokens: 0,
            cache_read_tokens: 0,
            cache_creation_tokens: 0,
            estimated_cost_usd: 0,
            error_rate: 0,
            avg_latency_ms: 0,
            last_active_at: '',
          },
        ],
      },
    }),
  ],
  args: { ...populated, initialTab: 'principals' },
};

/** More callers than a page holds: the search says that it reads this page alone. */
export const PrincipalsOverPages: Story = {
  decorators: [
    dashboardPage({
      ...routes(false),
      'GET /api/analytics/principals': { ...PRINCIPALS_PAGE, total: 45 },
    }),
  ],
  args: { ...populated, initialTab: 'principals' },
};

/** The runs integrations started, by the person their sender was matched to. */
export const StartedByPeople: Story = {
  decorators: [page],
  args: { ...populated, initialTab: 'started-by' },
};

export const StartedByPeopleEmpty: Story = {
  decorators: [emptyPage],
  args: { ...populated, initialTab: 'started-by' },
};

export const EmptyPeriod: Story = {
  args: { ...populated, initialData: emptyAnalytics('tenant', 7) },
  decorators: [emptyPage],
};

export const EmptyPrincipals: Story = {
  args: { ...populated, initialTab: 'principals' },
  decorators: [emptyPage],
};

export const LoadFailed: Story = {
  decorators: [page],
  args: { initialData: null, initialError: 'Failed to reach inference gateway', models: [] },
};

/** Thirty daily buckets: dense enough that the chart drops its point markers. */
export const ThirtyDays: Story = {
  decorators: [page],
  args: { ...populated, initialData: analyticsResponse('tenant', 30, 12_800) },
};

const LONG_MODEL = 'bedrock/anthropic.claude-sonnet-4-5-20250929-v1:0-regional-inference-profile';

/** Ten models, one with a very long id: the charts name the top four and sum the rest as Other. */
function withManyModels(base: AnalyticsResponse): AnalyticsResponse {
  const ids = Array.from({ length: 10 }, (_, i) =>
    i === 0 ? LONG_MODEL : `provider-${i}/model-${i}-instruct`,
  );
  return {
    ...base,
    cost_by_model: ids.map((model_id, i) => ({
      model_id,
      estimated_cost_usd: Math.round(4_000 / (i + 1)) / 10,
    })),
    tokens_by_model: base.buckets.flatMap((b) =>
      ids.map((model_id, i) => ({
        date: b.date,
        model_id,
        total_tokens: Math.round((b.prompt_tokens + b.completion_tokens) / (i + 1.5)),
      })),
    ),
  };
}

export const ManyModels: Story = {
  decorators: [page],
  args: { ...populated, initialData: withManyModels(analyticsResponse('tenant', 30, 12_800)) },
};

/** A caller with a very long email and id, and a page of them, to check the Callers table. */
const longCallers = {
  data: [
    {
      ...PRINCIPAL_ROWS[3]!,
      principal_id: 'usr_0a1b2c3d4e5f60718293a4b5c6d7e8f9',
      email: 'a.very.long.email.address.for.checking.truncation@subdomain.example-company.test',
      display_name: 'Alexandria Montgomery-Featherstonehaugh',
    },
    ...PRINCIPAL_ROWS,
  ],
  total: 60,
  page: 1,
  limit: 25,
};

export const LongIdentifiers: Story = {
  decorators: [dashboardPage({ ...routes(false), 'GET /api/analytics/principals': longCallers })],
  args: { ...populated, initialTab: 'principals' },
};

/** The first load is under way: the figures and chart are drawn as placeholders. */
export const Loading: Story = {
  decorators: [
    dashboardPage({
      ...routes(false),
      // The refetch the play function starts never answers.
      'GET /api/analytics': () => new Promise(() => {}),
    }),
  ],
  args: {
    initialData: null,
    initialError: 'Failed to reach inference gateway',
    models: MODEL_ROWS,
  },
  play: async ({ canvasElement }) => {
    await userEvent.click(await within(canvasElement).findByRole('button', { name: '30d' }));
  },
};

/** The gateway sends no row for a day without requests: the charts draw it empty. */
function withoutWeekends(base: AnalyticsResponse): AnalyticsResponse {
  const weekday = (date: string) => ![0, 6].includes(new Date(`${date}T00:00:00Z`).getUTCDay());
  return {
    ...base,
    buckets: base.buckets.filter((b) => weekday(b.date)),
    tokens_by_model: base.tokens_by_model.filter((b) => weekday(b.date)),
  };
}

/** Seven days, the period the control starts on, with the weekend among them empty. */
export const QuietWeekend: Story = {
  decorators: [page],
  args: { ...populated, initialData: withoutWeekends(analyticsResponse('tenant', 7, 12_800)) },
};
