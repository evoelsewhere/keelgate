/**
 * Mock data for the Runs page stories: runs as GET /api/v1/runs returns them, the BFF route
 * that pages and filters them as the server does, and run stream messages. One builder, a few
 * parameters.
 */

import type { MockRequest, MockRoutes } from '@keelgate/storybook/mock-api';
import type { MockStreamEvent } from '@keelgate/storybook/mock-event-source';
import type {
  AgentRunStats,
  QueuedRun,
  RunHandoff,
  RunSender,
  RunSource,
  RunState,
  RunStreamMessage,
  RunWithAttribution,
  TriggerKind,
} from '@keelgate/shared/api';
import { AGENT_TYPES } from '../../agents/_components/agents-mock-data';
import { RUN_CREATED } from '../_lib/runs-feed';

/** The signed-in person in the stories, whose runs Mine keeps. */
const ME = { id: 'usr_dev', name: 'Dev Operator' };

interface Template {
  agent: string;
  state: RunState;
  summary: string | null;
  by: { id: string; name: string } | { name: string; kind: TriggerKind };
  sources?: RunSource[];
}

const PR = (n: number): RunSource => ({
  kind: 'pull_request',
  url: `https://github.com/example-org/geo-utils/pull/${n}`,
  label: `PR #${n}`,
  provider: 'github',
});
const SLACK: RunSource = {
  kind: 'trigger',
  url: 'https://example.slack.com/archives/C1',
  label: '#platform-eng',
  provider: 'slack',
};
const ALERT: RunSource = {
  kind: 'trigger',
  url: 'https://alerts.example.com/1',
  label: 'Alert',
  provider: 'alertmanager',
};

const ANA = { id: 'usr_ana', name: 'Ana Ruiz' };
const SAM = { id: 'usr_sam', name: 'Sam Lee' };

const TEMPLATES: Template[] = [
  {
    agent: 'at_coder',
    state: 'idle',
    summary: 'Implementing KEEL-318: paginate the audit log endpoint.',
    by: ME,
  },
  {
    agent: 'at_security_reviewer',
    state: 'idle',
    summary: 'Working out why the nightly export job skips Sundays.',
    by: ME,
  },
  {
    agent: 'at_coder',
    state: 'budget_exhausted',
    summary: 'Migrating the rate limiter to the shared Redis cluster.',
    by: ME,
  },
  {
    agent: 'at_code_reviewer',
    state: 'active',
    summary: 'Reviewing pull request 412, which moves session storage to Redis.',
    by: { name: 'pr-review', kind: 'webhook' },
    sources: [PR(412)],
  },
  {
    agent: 'at_triage_bot',
    state: 'active',
    summary: 'Answering a question in #platform-eng about the retry budget for webhooks.',
    by: { name: 'platform-eng', kind: 'webhook' },
    sources: [SLACK],
  },
  {
    agent: 'at_incident_scribe',
    state: 'idle',
    summary: 'Writing up the Tuesday queue backlog incident.',
    by: ANA,
  },
  {
    agent: 'at_security_reviewer',
    state: 'active',
    summary: 'Drafting the 0.12 upgrade notes from the merged pull requests.',
    by: ME,
  },
  {
    agent: 'at_incident_scribe',
    state: 'active',
    summary: 'Summarising the p95 latency alert on the inference gateway.',
    by: { name: 'on-alert', kind: 'event' },
    sources: [ALERT],
  },
  {
    agent: 'at_release_notes',
    state: 'starting',
    summary: null,
    by: { name: 'nightly-notes', kind: 'scheduled' },
  },
  {
    agent: 'at_code_reviewer',
    state: 'completed',
    summary: 'Reviewed pull request 409 and left 6 inline comments.',
    by: { name: 'pr-review', kind: 'webhook' },
    sources: [PR(409)],
  },
  {
    agent: 'at_coder',
    state: 'failed',
    summary: 'Scanned the dependency bump in geo-utils; the sandbox ran out of disk.',
    by: { name: 'dependabot', kind: 'webhook' },
    sources: [PR(407)],
  },
  {
    agent: 'at_triage_bot',
    state: 'completed',
    summary: 'Answered why staging deploys queue behind production.',
    by: { name: 'platform-eng', kind: 'webhook' },
    sources: [SLACK],
  },
  {
    agent: 'at_release_notes',
    state: 'completed',
    summary: 'Wrote the weekly changelog for 14 merged pull requests.',
    by: { name: 'weekly-changelog', kind: 'scheduled' },
  },
  {
    agent: 'at_coder',
    state: 'completed',
    summary: 'Refactored the trigger dispatcher into smaller files.',
    by: SAM,
  },
  {
    agent: 'at_triage_bot',
    state: 'completed',
    summary: null,
    by: SAM,
  },
];

const MINUTE = 60_000;
const ENDED: RunState[] = ['completed', 'failed', 'terminated', 'budget_exhausted'];

function toRun(t: Template, i: number, now: number): RunWithAttribution {
  const agent = AGENT_TYPES.find((a) => a.id === t.agent)!;
  const started = now - (i * 7 + 2) * MINUTE * (i > 8 ? 6 : 1);
  const ended = ENDED.includes(t.state) ? started + (4 + i) * MINUTE : null;
  const at = (ms: number) => new Date(ms).toISOString();
  const trigger = 'kind' in t.by ? t.by : null;
  return {
    id: `run_${String(i + 1).padStart(4, '0')}a1b2c3`,
    tenant_id: 'ten_8f3a21',
    agent_type_id: agent.id,
    agent_name: agent.name,
    agent_slug: agent.slug,
    identity_mode: agent.identity_mode,
    state: t.state,
    instance_id: '',
    created_by: trigger ? 'system' : (t.by as { id: string }).id,
    created_by_name: trigger ? null : t.by.name,
    ...(trigger && {
      started_by: {
        trigger_id: `trg_${trigger.name}`,
        trigger_name: trigger.name,
        trigger_kind: trigger.kind,
      },
    }),
    sources: t.sources ?? [],
    started_at: t.state === 'starting' ? null : at(started),
    completed_at: ended === null ? null : at(ended),
    created_at: at(started),
    updated_at: at(ended ?? started),
    summary: t.summary,
    ...(t.state !== 'starting' &&
      t.state !== 'pending' && {
        tool_calls: 4 + ((i * 7) % 31),
        usage: {
          cost_usd: 0.08 + ((i * 13) % 40) / 25,
          input_tokens: 21_000,
          output_tokens: 3_400,
          request_count: 12,
        },
      }),
  };
}

/** Runs as the list returns them, newest first; past the templates' count they repeat. */
export function buildRuns({
  runs = TEMPLATES.length,
  now = Date.now(),
} = {}): RunWithAttribution[] {
  return Array.from({ length: runs }, (_, i) => toRun(TEMPLATES[i % TEMPLATES.length]!, i, now));
}

/**
 * Senders by template: the signed-in person's linked GitHub account, a Slack account matched by
 * email, an unmatched GitHub login, and an unmatched Slack account that reports no name.
 */
const SENDERS: Record<number, RunSender> = {
  3: {
    external_id: '4821',
    name: 'devop-example',
    user_id: ME.id,
    user_name: ME.name,
    match: 'link',
  },
  4: {
    external_id: 'U04ABCD12',
    name: 'ana',
    user_id: ANA.id,
    user_name: ANA.name,
    match: 'email',
  },
  9: { external_id: '9377', name: 'pat-reviewer', match: 'none' },
  11: { external_id: 'U07WXYZ34', match: 'none' },
};

/** The default runs, with a sender on two pull request runs and two Slack runs. */
export function buildRunsWithSenders(): RunWithAttribution[] {
  return buildRuns().map((r, i) => {
    const sender = SENDERS[i];
    return sender && r.started_by ? { ...r, started_by: { ...r.started_by, sender } } : r;
  });
}

/** Runs that agents handed on: a waiting one, one with a long trail, and the runs that went on. */
export function buildHandedOnRuns(): RunWithAttribution[] {
  const went = (run: RunWithAttribution): RunHandoff => ({
    run_id: run.id,
    agent_slug: run.agent_slug ?? '',
    agent_name: run.agent_name ?? '',
    state: run.state,
    created_at: run.created_at,
  });
  const runs = buildRuns();
  const pick = (...at: number[]) => at.map((i) => went(runs[i]!));
  return runs.map((r, i) =>
    i === 0
      ? { ...r, handed_to: pick(3) }
      : i === 1
        ? { ...r, handed_to: pick(9, 7, 4) }
        : i === 9
          ? { ...r, handed_to: pick(10, 11, 12, 9, 7) }
          : i === 12
            ? { ...r, handed_to: pick(11) }
            : r,
  );
}

/** The default runs with three queued ones: for memory, for their agent's limit and after a failed start. */
export function buildQueuedRuns(): RunWithAttribution[] {
  return buildRuns().map((r, i) =>
    i === 1 || i === 2 || i === 5
      ? { ...r, state: 'pending' as const, started_at: null, completed_at: null }
      : r,
  );
}

/** What the queued runs of `runs` wait for, as GET /api/v1/runs/queue says it. */
function queueOf(runs: RunWithAttribution[]): QueuedRun[] {
  const waits: Partial<QueuedRun>[] = [
    {
      reason: 'memory',
      needed_bytes: 5.6 * 2 ** 30,
      free_bytes: 1.6 * 2 ** 30,
      held_by: [{ id: 'at-builder', slug: 'builder', name: 'Builder' }],
      held_by_others: true,
      place: 1,
    },
    { reason: 'agent_limit', running: 2, limit: 2, place: 1 },
    { reason: 'retry', failures: 2, retry_at: new Date(Date.now() + 40_000).toISOString() },
  ];
  return runs
    .filter((r) => r.state === 'pending')
    .map((r, i) => ({
      run_id: r.id,
      agent: { id: r.agent_type_id, slug: r.agent_slug ?? '', name: r.agent_name ?? '' },
      reason: 'turn',
      since: r.created_at,
      ...waits[i],
    }));
}

/** Whether a run passes the list's filters, as keelgate-agents decides. */
function passes(r: RunWithAttribution, q: URLSearchParams): boolean {
  const states = q.get('state')?.split(',');
  const kind = q.get('trigger_kind');
  const text = q.get('q')?.toLowerCase();
  return (
    (!states || states.includes(r.state)) &&
    (q.get('mine') !== 'true' ||
      r.created_by === ME.id ||
      r.started_by?.sender?.user_id === ME.id) &&
    (q.get('created_by') !== 'me' || r.created_by === ME.id) &&
    (q.get('started_by_user') !== 'me' || r.started_by?.sender?.user_id === ME.id) &&
    // The mock runs record no reason, so every failed one passes.
    (!q.get('error') || r.state === 'failed') &&
    (!q.get('ended_after') || (r.completed_at ?? '') >= q.get('ended_after')!) &&
    (!q.get('ended_before') ||
      (r.completed_at !== null && r.completed_at < q.get('ended_before')!)) &&
    (!q.get('agent_type_id') || r.agent_type_id === q.get('agent_type_id')) &&
    (!kind || (kind === 'none' ? !r.started_by : r.started_by?.trigger_kind === kind)) &&
    (!text ||
      [r.summary, r.agent_name, r.created_by_name, r.started_by?.trigger_name].some((s) =>
        s?.toLowerCase().includes(text),
      ))
  );
}

/** One page of `runs` for the request, paged by an offset cursor and filtered like the server. */
function runsPage(runs: RunWithAttribution[], { url }: MockRequest) {
  const q = url.searchParams;
  const matching = runs.filter((r) => passes(r, q));
  const from = Number(q.get('cursor') ?? 0);
  const limit = Number(q.get('limit') ?? 50);
  const next = from + limit < matching.length ? String(from + limit) : null;
  return { data: matching.slice(from, from + limit), next_cursor: next };
}

const failedRuns = (status: number) =>
  new Response(
    JSON.stringify({ code: 'upstream_error', message: 'Could not load runs. Try again.' }),
    {
      status,
      headers: { 'Content-Type': 'application/json' },
    },
  );

const LIVE_STATES = ['pending', 'starting', 'active', 'completing'];

/** The run stats of `runs`, as GET /api/v1/runs/stats counts them. */
export function statsFor(runs: RunWithAttribution[], now = Date.now()): AgentRunStats {
  const byState: AgentRunStats['current']['by_state'] = {};
  for (const r of runs) byState[r.state] = (byState[r.state] ?? 0) + 1;
  const live = runs.filter((r) => LIVE_STATES.includes(r.state));
  const recentFailures = runs.filter(
    (r) => r.state === 'failed' && now - Date.parse(r.completed_at ?? r.updated_at) < 86_400_000,
  );
  return {
    total: runs.length,
    triggered: runs.filter((r) => r.started_by).length,
    completed: byState.completed ?? 0,
    failed: recentFailures.length,
    durations: {
      median_ms: 0,
      p95_ms: 0,
      p99_ms: 0,
      longest_ms: 0,
      capped: false,
      buckets: [],
      overflow: 0,
    },
    current: {
      total: runs.length,
      by_state: byState,
      live: live.length,
      live_by_agent_type: {},
      longest_live_ms: Math.max(
        0,
        ...live.map((r) => (r.started_at ? now - Date.parse(r.started_at) : 0)),
      ),
    },
  };
}

/** The run list and run stats routes over `runs`. */
export function runsRoutes(runs: RunWithAttribution[]): MockRoutes {
  return {
    'GET /api/agents/types': { data: AGENT_TYPES },
    'GET /api/agents/runs/stats': { data: statsFor(runs) },
    'GET /api/agents/runs/queue': { data: queueOf(runs) },
    'GET /api/agents/runs': (request: MockRequest) => runsPage(runs, request),
  };
}

/** A route that answers every run list request with `status`; the counts still read. */
export const failingRunsRoutes = (status: number): MockRoutes => ({
  'GET /api/agents/types': { data: AGENT_TYPES },
  'GET /api/agents/runs/stats': { data: statsFor(buildRuns()) },
  'GET /api/agents/runs': () => failedRuns(status),
});

/** A route that answers the first run list request with `runs` and fails every later one. */
export function failingReloadRoutes(runs: RunWithAttribution[]): MockRoutes {
  let calls = 0;
  return {
    'GET /api/agents/types': { data: AGENT_TYPES },
    'GET /api/agents/runs': (request: MockRequest) =>
      calls++ === 0 ? runsPage(runs, request) : failedRuns(502),
  };
}

/** A run list route that never answers, for the loading state. */
export const pendingRunsRoutes: MockRoutes = {
  'GET /api/agents/types': { data: AGENT_TYPES },
  'GET /api/agents/runs/stats': () => new Promise(() => {}),
  'GET /api/agents/runs': () => new Promise(() => {}),
};

let seq = 48_000;

/** One `event: run` message, sent `delayMs` after the stream opens. */
export function runEvent(run: RunWithAttribution, type: string, delayMs: number): MockStreamEvent {
  seq += 1;
  const data: RunStreamMessage = { type, matches: true, run };
  return { type: 'run', id: String(seq), data, delayMs };
}

/** Streams where only the first one opened sends `event: reset`, so the page reloads once. */
export function resetOnce(delayMs: number): () => MockStreamEvent[] {
  let opened = 0;
  return () => (opened++ === 0 ? [{ type: 'reset', data: {}, delayMs }] : []);
}

/** A run a person has just started: no title yet, then it starts and gets its title. */
export function liveRunEvents(startAt: number): MockStreamEvent[] {
  const now = Date.now() + startAt;
  const created: RunWithAttribution = {
    ...toRun({ agent: 'at_coder', state: 'pending', summary: null, by: ME }, 0, now),
    id: 'run_live0001',
    started_at: null,
  };
  const at = (ms: number) => new Date(now + ms).toISOString();
  return [
    runEvent(created, RUN_CREATED, startAt),
    runEvent(
      { ...created, state: 'active', started_at: at(1000), updated_at: at(1000) },
      'agents.run.started.v1',
      startAt + 1000,
    ),
    runEvent(
      {
        ...created,
        state: 'active',
        started_at: at(1000),
        updated_at: at(2000),
        summary: 'Adding retries to the webhook dispatcher.',
      },
      'agents.run.summarized.v1',
      startAt + 2000,
    ),
  ];
}
