/** Mock figures for the monitoring widgets: a busy week with one agent and one model in trouble. */

import type {
  AgentActivity,
  AgentInsightsPeriod,
  Environment,
  ModelHealth,
  PlatformHealth,
  QueuedRun,
  RunActivity,
  RunAgentRef,
  RunBucket,
  RunFailures,
  RuntimeCapacity,
  TriggerStatsBucket,
} from '@keelgate/shared/api';

const MINUTE = 60_000;
const HOUR = 60 * MINUTE;
const DAY = 24 * HOUR;
const GIB = 2 ** 30;
const iso = (ms: number) => new Date(ms).toISOString();
const ago = (ms: number) => iso(Date.now() - ms);

const agent = (slug: string, name: string): RunAgentRef => ({ id: `at-${slug}`, slug, name });
const CODER = agent('coder', 'Coder');
const REVIEWER = agent('code-reviewer', 'Code Reviewer');
const TRIAGE = agent('triage-bot', 'Triage Bot');
const SECURITY = agent('security-reviewer', 'Security Reviewer');
const SCRIBE = agent('incident-scribe', 'Incident Scribe');

/** The slices of a period as the services cut them, in UTC days. */
export function mockBuckets(
  period: AgentInsightsPeriod,
  hours = 3,
): { start: string; end: string }[] {
  const now = Date.now();
  const cut = (first: number, step: number, n: number) =>
    Array.from({ length: n }, (_, i) => ({
      start: iso(first + i * step),
      end: iso(i === n - 1 ? now : first + (i + 1) * step),
    }));
  if (period === '24h') return cut(now - DAY, hours * HOUR, 24 / hours);
  const [days, step] = period === '7d' ? [7, 1] : period === '30d' ? [30, 3] : [90, 6];
  const today = Math.floor(now / DAY) * DAY;
  return cut(today - (days - 1) * DAY, step * DAY, days / step);
}

const COMPLETED = [14, 22, 19, 8, 6, 27, 30, 24, 21, 17, 12, 26, 29, 20, 18];
const FAILED = [1, 0, 2, 0, 0, 5, 1, 0, 1, 3, 0, 1, 0, 2, 1];
const STOPPED = [0, 0, 1, 0, 0, 1, 1, 0, 0, 0, 0, 1, 0, 0, 0];
const at = (list: number[], i: number) => list[i % list.length]!;

export function mockActivity(period: AgentInsightsPeriod): RunActivity {
  const buckets = mockBuckets(period).map((b, i): RunBucket => ({
    ...b,
    completed: at(COMPLETED, i),
    failed: at(FAILED, i),
    budget_exhausted: at(STOPPED, i),
  }));
  const sum = (key: 'completed' | 'failed' | 'budget_exhausted') =>
    buckets.reduce((n, b) => n + b[key], 0);
  const row = (
    ref: RunAgentRef,
    [completed, failed, stopped]: [number, number, number],
    p95_ms: number,
    shift: number,
  ): AgentActivity => ({
    agent: ref,
    completed,
    failed,
    budget_exhausted: stopped,
    p95_ms,
    trend: buckets.map((_, i) => Math.round(at(COMPLETED, i + shift) / 3)),
  });
  return {
    time_zone: 'UTC',
    completed: sum('completed'),
    failed: sum('failed'),
    budget_exhausted: sum('budget_exhausted'),
    buckets,
    previous: { completed: 112, failed: 14, budget_exhausted: 2, median_ms: 281_000 },
    agents: [
      row(TRIAGE, [14, 6, 0], 412_000, 3),
      row(CODER, [48, 2, 3], 1_740_000, 0),
      row(SECURITY, [21, 1, 0], 905_000, 5),
      row(REVIEWER, [37, 0, 0], 268_000, 1),
      row(SCRIBE, [6, 0, 0], 96_000, 7),
    ],
    agents_total: 5,
  };
}

export const mockFailures = (period: AgentInsightsPeriod): RunFailures => {
  const buckets = mockBuckets(period);
  return {
    from: buckets[0]!.start,
    to: buckets.at(-1)!.end,
    total: 12,
    capped: false,
    reasons: [
      {
        error: 'start_failed',
        count: 5,
        last_at: ago(2 * HOUR),
        agents: [{ agent: TRIAGE, count: 5 }],
        agents_total: 1,
      },
      {
        error: 'budget_exhausted',
        count: 3,
        last_at: ago(5 * HOUR),
        agents: [{ agent: CODER, count: 3 }],
        agents_total: 1,
      },
      {
        error: 'out_of_memory',
        count: 3,
        last_at: ago(9 * HOUR),
        agents: [
          { agent: CODER, count: 2 },
          { agent: SECURITY, count: 1 },
        ],
        agents_total: 2,
      },
      {
        error: 'unknown',
        count: 1,
        last_at: ago(30 * HOUR),
        agents: [{ agent: TRIAGE, count: 1 }],
        agents_total: 1,
      },
    ],
  };
};

export const mockQueue = (): QueuedRun[] => [
  ...[14, 9, 3].map((minutes, i): QueuedRun => ({
    run_id: `queued-${i}`,
    agent: SECURITY,
    reason: 'memory',
    since: ago(minutes * MINUTE),
    needed_bytes: 5.6 * GIB,
    free_bytes: 1.5 * GIB,
    held_by: [CODER],
    held_by_others: true,
    place: i + 1,
  })),
  {
    run_id: 'queued-limit',
    agent: CODER,
    reason: 'agent_limit',
    since: ago(6 * MINUTE),
    running: 2,
    limit: 2,
    place: 1,
  },
  {
    run_id: 'queued-retry',
    agent: TRIAGE,
    reason: 'retry',
    since: ago(MINUTE),
    failures: 2,
    retry_at: iso(Date.now() + 40_000),
  },
];

export const mockCapacity = (): RuntimeCapacity => ({
  known: true,
  read_at: ago(24_000),
  cpus: 8,
  budget_bytes: 14 * GIB,
  reserved_bytes: 12.5 * GIB,
  free_bytes: 1.5 * GIB,
  agent_bytes: 3.5 * GIB,
  sandbox_bytes: 7 * GIB,
  other_bytes: 2 * GIB,
  agents: [
    { agent: CODER, bytes: 6.5 * GIB },
    { agent: REVIEWER, bytes: 2.5 * GIB },
    { agent: SECURITY, bytes: 1.5 * GIB },
  ],
  agents_total: 3,
  containers: { working: 7, starting: 1, draining: 1, spare: 1 },
});

const REQUESTS = [180, 240, 210, 90, 60, 310, 330];
const FAILED_CALLS = [2, 3, 1, 0, 1, 24, 6];
const LATENCY = [4200, 4600, 4100, 3900, 3800, 9800, 5200];

export function mockModelHealth(period: AgentInsightsPeriod): ModelHealth {
  const buckets = mockBuckets(period, 1).map((b, i) => {
    // Nobody works in the early hours, so there is nothing to say of them.
    const quiet = period === '24h' && i > 4 && i < 9;
    return {
      ...b,
      requests: quiet ? 0 : at(REQUESTS, i),
      failed: quiet ? 0 : at(FAILED_CALLS, i),
      p95_latency_ms: quiet ? null : at(LATENCY, i),
      cache_hit_rate: quiet ? null : 0.58 + (i % 4) * 0.05,
    };
  });
  const requests = buckets.reduce((n, b) => n + b.requests, 0);
  const failed = buckets.reduce((n, b) => n + b.failed, 0);
  return {
    time_zone: 'UTC',
    requests,
    failed,
    p95_latency_ms: 6100,
    cache_hit_rate: 0.64,
    buckets,
    previous: { requests: 1180, failed: 14, p95_latency_ms: 4300, cache_hit_rate: 0.61 },
    models_from: ago(DAY),
    models: [
      {
        model_id: 'claude/opus-4-8',
        requests: 210,
        failed: 26,
        p95_latency_ms: 11_400,
        cache_hit_rate: 0.7,
      },
      {
        model_id: 'gpt/gpt-5.2',
        requests: 96,
        failed: 4,
        p95_latency_ms: 5200,
        cache_hit_rate: 0.4,
      },
      {
        model_id: 'claude/haiku-4-5',
        requests: 330,
        failed: 0,
        p95_latency_ms: 1300,
        cache_hit_rate: 0.6,
      },
    ],
    failures: [
      {
        status: 'provider_error',
        count: Math.max(1, failed - 11),
        models: [
          { model_id: 'claude/opus-4-8', count: Math.max(1, failed - 15) },
          { model_id: 'gpt/gpt-5.2', count: 4 },
        ],
        models_total: 2,
      },
      {
        status: 'timeout',
        count: 6,
        models: [{ model_id: 'claude/opus-4-8', count: 6 }],
        models_total: 1,
      },
      {
        status: 'budget_exceeded',
        count: 3,
        models: [{ model_id: 'claude/opus-4-8', count: 3 }],
        models_total: 1,
      },
      {
        status: 'policy_denied',
        count: 2,
        models: [{ model_id: 'gpt/gpt-5.2', count: 2 }],
        models_total: 1,
      },
    ],
  };
}

export const mockPlatformHealth = (): PlatformHealth => ({
  checked_at: ago(4_000),
  services: [
    { id: 'identity', status: 'up' },
    { id: 'policy', status: 'up', latency_ms: 4 },
    { id: 'agents', status: 'up', latency_ms: 6 },
    { id: 'triggers', status: 'up', latency_ms: 5 },
    { id: 'models', status: 'slow', latency_ms: 1240 },
    { id: 'tools', status: 'up', latency_ms: 7 },
    { id: 'egress', status: 'up', latency_ms: 3 },
    { id: 'events', status: 'up', latency_ms: 5 },
    { id: 'skills', status: 'no_answer' },
  ],
  dependencies: [
    { id: 'database', status: 'up', latency_ms: 2 },
    { id: 'cache', status: 'up', latency_ms: 1 },
  ],
  event_relay: { waiting: 14, oldest_waiting_seconds: 95, dead: 2, counted_up_to: 1000 },
});

const environment = (
  slug: string,
  name: string,
  memory: string,
  rest: Partial<Environment>,
): Environment => ({
  id: `env-${slug}`,
  tenant_id: 'acme',
  slug,
  name,
  description: '',
  sandbox_image: 'base',
  size: { cpu: '2', memory, disk: '10Gi' },
  egress_hosts: [],
  connectors: [],
  created_at: ago(40 * DAY),
  updated_at: ago(3 * DAY),
  failed_setups: 0,
  ...rest,
});

const usage = (runs: number, peak: number, oom: number) => ({
  runs,
  days: 30,
  peak_memory_bytes: peak * GIB,
  cpu_seconds: 180,
  out_of_memory_runs: oom,
  services: [],
});

export const mockEnvironments = (): Environment[] => [
  environment('web', 'Web app', '8Gi', {
    usage: {
      ...usage(41, 2.1, 0),
      suggestion: {
        size: 'medium',
        memory: '4Gi',
        reason:
          'The 41 runs in 30 days used at most 2.1 GB of 8 GB. Medium leaves room above that.',
      },
    },
  }),
  environment('monorepo', 'Monorepo', '4Gi', { usage: usage(28, 4, 3) }),
  environment('data', 'Data jobs', '4Gi', { usage: usage(12, 2.6, 0), failed_setups: 2 }),
  environment('new', 'Fresh one', '4Gi', {}),
];

/** The slices of a trigger's stats. `last` is what came of its newest deliveries. */
export function mockTriggerBuckets(
  window: string,
  scale: number,
  last?: { started: number; failed: number },
): TriggerStatsBucket[] {
  const [step, n] = window === '7d' ? [12 * HOUR, 15] : [2 * HOUR, 13];
  const newest = Math.floor(Date.now() / step) * step;
  return Array.from({ length: n }, (_, i) => ({
    start: iso(newest - (n - 1 - i) * step),
    started: Math.round((at(COMPLETED, i) * scale) / 10),
    failed: i % 7 === 5 ? Math.ceil(scale / 4) : 0,
    other: Math.round((at(COMPLETED, i + 4) * scale) / 30),
    ...(i === n - 1 && last),
  }));
}

/** The insights as far as the agent table reads them. */
export const mockInsightsStub = () => ({
  usage: [{ agent_slug: 'coder', estimated_cost_usd: 12.5 }],
});
