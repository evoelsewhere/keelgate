// Example data for the stories and tests of the page of tickets.

import type {
  QueuedRun,
  RunAgentRef,
  RunState,
  RunWithAttribution,
  Ticket,
  TicketObject,
  TicketPage,
  TicketStage,
} from '@keelgate/shared/api';
import type { MockRequest, MockRoutes } from '@keelgate/storybook/mock-api';
import { buildTime } from './ticket-time-mock-data';

const agent = (slug: string, name: string): RunAgentRef => ({ id: `at-${slug}`, slug, name });
const SCOPER = agent('scoper', 'Scoper');
const BUILDER = agent('builder', 'Builder');
const REVIEWER = agent('reviewer', 'Reviewer');
const QA = agent('qa', 'QA');

const ago = (minutes: number) => new Date(Date.now() - minutes * 60_000).toISOString();

function object(
  n: number,
  title: string,
  stage: TicketStage | null = null,
  more: Partial<TicketObject> = {},
): TicketObject {
  const issue = more.kind !== 'pull_request';
  return {
    key: `github:github.com/acme/api#${n}`,
    kind: 'issue',
    provider: 'github',
    label: `acme/api#${n}`,
    title,
    url: `https://github.com/acme/api/${issue ? 'issues' : 'pull'}/${n}`,
    stage,
    stage_unknown: false,
    heard_at: ago(3),
    ...more,
  };
}

function ticket(
  id: string,
  group: Ticket['group'],
  run: [agent: RunAgentRef, state: RunState, minutes: number],
  objects: TicketObject[],
  more: Partial<Ticket> = {},
): Ticket {
  const [by, state, minutes] = run;
  return {
    id,
    group,
    title: objects[0]?.title ?? '',
    objects,
    stage: objects.reduce<TicketStage | null>((_, o) => o.stage, null),
    stage_unknown: false,
    run: { id: `run-${id}`, agent: by, state, since: ago(minutes) },
    runs: 1,
    cost_usd: 0,
    others_hidden: false,
    ...more,
  };
}

/** Tickets in every place: two that wait for a person, three at work or queued, and five others. */
export const buildTickets = (): Ticket[] => [
  ticket(
    'retry',
    'waiting',
    [BUILDER, 'idle', 42],
    [
      object(118, 'Retry a failed upload without losing its place', {
        name: 'build',
        since: ago(190),
      }),
      object(
        131,
        'Resume uploads from the last stored part',
        { name: 'review', since: ago(55) },
        { kind: 'pull_request' },
      ),
    ],
    { runs: 5, cost_usd: 12.4 },
  ),
  ticket(
    'quota',
    'waiting',
    [SCOPER, 'idle', 185],
    [
      object(140, 'Say how much of the quota is left before an import starts', {
        name: 'spec',
        since: ago(200),
      }),
    ],
    { cost_usd: 0.86 },
  ),
  ticket(
    'dates',
    'working',
    [REVIEWER, 'active', 7],
    [
      object(97, 'Dates in the export ignore the time zone of the reader', {
        name: 'review',
        since: ago(8),
      }),
    ],
    { runs: 3, cost_usd: 7.15, others_hidden: true },
  ),
  ticket(
    'cache',
    'working',
    [BUILDER, 'pending', 4],
    [object(143, 'Cache the list of regions', { name: 'build', since: ago(4) })],
    { runs: 2, cost_usd: 1.02 },
  ),
  ticket(
    'login',
    'working',
    [QA, 'active', 12],
    [
      object(139, 'Keep the page a person came from after the sign-in', {
        name: 'qa',
        since: null,
      }),
    ],
    { runs: 4, cost_usd: 9.3 },
  ),
  ticket(
    'typo',
    'resting',
    [BUILDER, 'failed', 95],
    [object(128, 'Search finds no result with a trailing space', null)],
    { runs: 2, cost_usd: 2.71 },
  ),
  ticket(
    'untold',
    'resting',
    [REVIEWER, 'completed', 60 * 26],
    [object(88, '', null, { kind: 'pull_request', stage_unknown: true, heard_at: null })],
    { title: '', stage_unknown: true, cost_usd: 0.42 },
  ),
  ticket(
    'webhook',
    'resting',
    [QA, 'completed', 60 * 50],
    [object(76, 'Sign outgoing webhooks', { name: 'merge', since: ago(60 * 50) })],
    { runs: 8, cost_usd: 21.95 },
  ),
];

/** A chain of runs for the first ticket: what opens under its line. */
export const buildChain = (): RunWithAttribution[] =>
  (
    [
      ['scoper', 'Scoper', 'completed', 330, 0.74],
      ['builder', 'Builder', 'completed', 250, 4.1],
      ['reviewer', 'Reviewer', 'completed', 180, 1.36],
      ['builder', 'Builder', 'failed', 120, 2.2],
      ['builder', 'Builder', 'idle', 70, 4],
    ] as const
  ).map(([slug, name, state, minutes, cost], i) => ({
    id: i === 4 ? 'run-retry' : `run-retry-${i}`,
    tenant_id: 'tenant-1',
    agent_type_id: `at-${slug}`,
    agent_slug: slug,
    agent_name: name,
    state,
    instance_id: '',
    created_by: 'trigger:labels',
    started_at: ago(minutes),
    completed_at: state === 'idle' ? null : ago(minutes - 25),
    created_at: ago(minutes),
    updated_at: ago(minutes - 25),
    usage: {
      cost_usd: cost,
      input_tokens: 0,
      output_tokens: 0,
      cache_read_tokens: 0,
      cache_creation_tokens: 0,
      request_count: 1,
    },
  }));

const QUEUE: QueuedRun[] = [
  {
    run_id: 'run-cache',
    agent: BUILDER,
    reason: 'agent_limit',
    since: ago(4),
    running: 2,
    limit: 2,
    place: 1,
  },
];

export const pageOf = (tickets: Ticket[], more: Partial<TicketPage> = {}): TicketPage => ({
  tickets,
  stage_prefix: 'stage:',
  stage_prefix_declared: false,
  next_cursor: null,
  limit: 25,
  ...more,
});

/** The routes of the page. With `next`, the tickets come in two pages. */
export function ticketsRoutes(
  tickets: Ticket[],
  more: Partial<TicketPage> = {},
  next = false,
): MockRoutes {
  return {
    'GET /api/agents/runs/queue': { data: QUEUE },
    'GET /api/agents/runs/:id/chain': {
      runs: buildChain(),
      linked_by: null,
      total: { cost_usd: 12.4, runs: 5, others_hidden: false },
    },
    'GET /api/agents/runs/tickets/:id/time': { data: buildTime({ open: true }) },
    'PUT /api/agent-defaults': ({ body }: MockRequest) => ({
      data: { repository_content: true, ...(body as object) },
    }),
    'GET /api/agents/runs/tickets': ({ url }: MockRequest) => ({
      data: !next
        ? pageOf(tickets, more)
        : url.searchParams.get('cursor')
          ? pageOf(tickets.slice(5), more)
          : pageOf(tickets.slice(0, 5), { ...more, next_cursor: 'second' }),
    }),
  };
}

/** The same tickets as an organization sees them that names no stage. */
export const withoutStages = (tickets: Ticket[]): Ticket[] =>
  tickets.map((t) => ({
    ...t,
    stage: null,
    stage_unknown: false,
    objects: t.objects.map((o) => ({ ...o, stage: null, stage_unknown: false })),
  }));
