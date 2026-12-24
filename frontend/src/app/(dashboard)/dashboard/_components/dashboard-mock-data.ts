/** Mock BFF routes for the dashboard's stories and tests, built from the mock data of its features. */

import type { MockRequest, MockRoutes } from '@keelgate/storybook/mock-api';
import type { AgentInsightsPeriod, AgentRunStats, Trigger } from '@keelgate/shared/api';
import { mockInsightsResponse } from '../../agents/_components/agents-insights-mock-data';
import { buildEvents } from '../../events/_components/events-story-data';
import {
  DEFAULT_INTEGRATIONS,
  listOf,
} from '../../integrations/_components/integrations-mock-data';
import { buildRuns, runsRoutes, statsFor } from '../../runs/_components/runs-mock-data';

const HOUR = 3_600_000;
const ago = (ms: number) => new Date(Date.now() - ms).toISOString();

const trigger = (id: string, name: string, kind: Trigger['kind'], counts: number[], over = {}) => ({
  id,
  name,
  kind,
  enabled: true,
  stats: {
    last_fired_at: ago(counts[0]! > 0 ? HOUR : 90 * HOUR),
    deliveries: counts[0]!,
    started: counts[1]!,
    failed: counts[2]!,
    status_counts: {},
    buckets: [],
  },
  ...over,
});

const TRIGGERS = [
  trigger('trg_pr', 'pr-review', 'webhook', [38, 34, 1]),
  trigger('trg_slack', 'platform-eng', 'webhook', [17, 15, 0]),
  trigger('trg_alert', 'on-alert', 'event', [6, 4, 2]),
  trigger('trg_sync', 'nightly-sync', 'scheduled', [5, 0, 5], {
    enabled: false,
    auto_paused_at: ago(3 * HOUR),
  }),
];

const stats = (): AgentRunStats => ({
  ...statsFor(buildRuns()),
  total: 148,
  triggered: 111,
  completed: 126,
  failed: 9,
  durations: {
    median_ms: 252_000,
    p95_ms: 1_380_000,
    p99_ms: 1_800_000,
    longest_ms: 2_700_000,
    capped: true,
    buckets: [41, 33, 22, 14, 9, 6, 4, 2, 2, 1],
    overflow: 1,
  },
});

export function dashboardRoutes(): MockRoutes {
  const events = buildEvents().map((event, i) => ({
    seq: 1000 - i,
    recorded_at: event.time,
    event,
  }));
  return {
    ...runsRoutes(buildRuns()),
    'GET /api/agents/runs/stats': { data: stats() },
    'GET /api/agents/insights': ({ url }: MockRequest) =>
      mockInsightsResponse((url.searchParams.get('period') ?? '7d') as AgentInsightsPeriod),
    'GET /api/triggers': {
      data: {
        triggers: TRIGGERS,
        stats: {
          deliveries: 66,
          started: 53,
          failed: 8,
          dispatch_p50_ms: 840,
          dispatch_p95_ms: 2300,
        },
      },
    },
    'GET /api/events': ({ url }: MockRequest) => ({
      data: { events: events.slice(0, Number(url.searchParams.get('limit'))), next_cursor: null },
    }),
    'GET /api/integrations': { data: listOf(DEFAULT_INTEGRATIONS) },
    'GET /api/usage/budget': {
      monthly_budget_usd: 50,
      current_spend_usd: 18.4,
      spend_limit_reached: false,
      has_limit: true,
    },
    'GET /api/analytics/me': {
      kpis: { estimated_cost_usd: 6.12, total_requests: 412, total_tokens: 3_480_000 },
    },
    'PUT /api/preferences': () => new Response(null, { status: 204 }),
  };
}

/** Every read fails. */
export function failingDashboardRoutes(): MockRoutes {
  return Object.fromEntries(
    Object.keys(dashboardRoutes()).map((route) => [
      route,
      () => new Response(null, { status: 502 }),
    ]),
  );
}
