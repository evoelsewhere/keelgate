/** Mock BFF routes for the dashboard's stories and tests, built from the mock data of its features. */

import type { MockRequest, MockRoutes } from '@keelgate/storybook/mock-api';
import type {
  AgentInsightsPeriod,
  AgentRunStats,
  Trigger,
  TriggerStatsBucket,
} from '@keelgate/shared/api';
import { mockInsightsResponse } from '../../agents/_components/agents-insights-mock-data';
import { buildEvents } from '../../events/_components/events-story-data';
import {
  DEFAULT_INTEGRATIONS,
  listOf,
} from '../../integrations/_components/integrations-mock-data';
import {
  ALERT_DESK,
  DESK,
  DESK_ACTIVITY,
  factoryRoutes,
  NO_ACTIVITY,
  RELEASE_NOTES,
} from '../../factories/_components/factories-mock-data';
import { buildRuns, runsRoutes, statsFor } from '../../runs/_components/runs-mock-data';
import {
  mockActivity,
  mockCapacity,
  mockEnvironments,
  mockFailures,
  mockModelHealth,
  mockPlatformHealth,
  mockQueue,
  mockTriggerBuckets,
} from './monitoring-mock-data';

const periodOf = (url: URL) => (url.searchParams.get('period') ?? '7d') as AgentInsightsPeriod;

const HOUR = 3_600_000;
const ago = (ms: number) => new Date(Date.now() - ms).toISOString();

const trigger = (
  id: string,
  name: string,
  kind: Trigger['kind'],
  buckets: TriggerStatsBucket[],
  over = {},
) => {
  const sum = (key: 'started' | 'failed' | 'other') => buckets.reduce((n, b) => n + b[key], 0);
  const [started, failed] = [sum('started'), sum('failed')];
  return {
    id,
    name,
    kind,
    enabled: true,
    stats: {
      last_fired_at: ago(started + failed > 0 ? HOUR : 90 * HOUR),
      deliveries: started + failed + sum('other'),
      started,
      failed,
      status_counts: {},
      buckets,
    },
    ...over,
  };
};

const triggersIn = (window: string) => [
  trigger('trg_pr', 'pr-review', 'webhook', mockTriggerBuckets(window, 4)),
  trigger('trg_slack', 'platform-eng', 'webhook', mockTriggerBuckets(window, 2)),
  trigger(
    'trg_alert',
    'on-alert',
    'event',
    mockTriggerBuckets(window, 1, { started: 0, failed: 2 }),
  ),
  trigger(
    'trg_sync',
    'nightly-sync',
    'scheduled',
    mockTriggerBuckets(window, 0, { started: 0, failed: 5 }),
    {
      enabled: false,
      auto_paused_at: ago(3 * HOUR),
    },
  ),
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
    'GET /api/agents/insights': ({ url }: MockRequest) => mockInsightsResponse(periodOf(url)),
    'GET /api/agents/runs/queue': { data: mockQueue(), total: mockQueue().length },
    'GET /api/agents/runs/activity': ({ url }: MockRequest) => ({
      data: mockActivity(periodOf(url)),
    }),
    'GET /api/agents/runs/failures': ({ url }: MockRequest) => ({
      data: mockFailures(periodOf(url)),
    }),
    'GET /api/runtime-capacity': () => ({ data: mockCapacity() }),
    // Without its triggers, which would take the place of the dashboard's own.
    ...Object.fromEntries(
      Object.entries(
        factoryRoutes([
          [DESK, DESK_ACTIVITY()],
          [RELEASE_NOTES, NO_ACTIVITY(RELEASE_NOTES)],
          [ALERT_DESK, NO_ACTIVITY(ALERT_DESK)],
        ]),
      ).filter(([route]) => route.includes('/factories')),
    ),
    'GET /api/analytics/model-health': ({ url }: MockRequest) => ({
      data: mockModelHealth(periodOf(url)),
    }),
    'GET /api/platform-health': () => ({ data: mockPlatformHealth() }),
    'GET /api/agents/environments': { data: mockEnvironments() },
    'GET /api/triggers': ({ url }: MockRequest) => {
      const triggers = triggersIn(url.searchParams.get('window') ?? '24h');
      const sum = (key: 'deliveries' | 'started' | 'failed') =>
        triggers.reduce((n, t) => n + t.stats[key], 0);
      return {
        data: {
          triggers,
          stats: {
            // Some of them reached no trigger.
            deliveries: sum('deliveries') + 31,
            started: sum('started'),
            failed: sum('failed'),
            dispatch_p50_ms: 840,
            dispatch_p95_ms: 2300,
          },
        },
      };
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

const nothing = { completed: 0, failed: 0, budget_exhausted: 0 };
const noCalls = { requests: 0, failed: 0, p95_latency_ms: null, cache_hit_rate: null };

/** A new install, where nothing ran, waits or was called yet. */
export function quietDashboardRoutes(): MockRoutes {
  return {
    ...dashboardRoutes(),
    'GET /api/agents/factories': { factories: [] },
    'GET /api/agents/runs': { data: [], next_cursor: null },
    'GET /api/agents/runs/stats': { data: statsFor([]) },
    'GET /api/agents/runs/queue': { data: [], total: 0 },
    'GET /api/agents/runs/activity': ({ url }: MockRequest) => ({
      data: {
        ...mockActivity(periodOf(url)),
        ...nothing,
        buckets: mockActivity(periodOf(url)).buckets.map((b) => ({ ...b, ...nothing })),
        previous: { ...nothing, median_ms: 0 },
        agents: [],
        agents_total: 0,
      },
    }),
    'GET /api/agents/runs/failures': ({ url }: MockRequest) => ({
      data: { ...mockFailures(periodOf(url)), total: 0, reasons: [] },
    }),
    'GET /api/runtime-capacity': {
      data: {
        ...mockCapacity(),
        reserved_bytes: 0,
        free_bytes: mockCapacity().budget_bytes,
        agent_bytes: 0,
        sandbox_bytes: 0,
        other_bytes: 0,
        agents: [],
        agents_total: 0,
        containers: { working: 0, starting: 0, draining: 0, spare: 1 },
      },
    },
    'GET /api/analytics/model-health': ({ url }: MockRequest) => ({
      data: {
        ...mockModelHealth(periodOf(url)),
        ...noCalls,
        buckets: [],
        previous: noCalls,
        models: [],
        failures: [],
      },
    }),
    'GET /api/platform-health': {
      data: {
        ...mockPlatformHealth(),
        services: mockPlatformHealth().services.map(({ id }) => ({
          id,
          status: 'up',
          latency_ms: 4,
        })),
        event_relay: { waiting: 0, oldest_waiting_seconds: 0, dead: 0, counted_up_to: 1000 },
      },
    },
    'GET /api/agents/environments': { data: [] },
    'GET /api/triggers': { data: { triggers: [] } },
    'GET /api/events': { data: { events: [], next_cursor: null } },
  };
}
