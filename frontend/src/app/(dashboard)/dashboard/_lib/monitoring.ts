// How the monitoring widgets read their figures: the words for a change, the queue by what it waits
// for, the deliveries over time, and what is in trouble first. Pure, so the tests share it.

import type {
  AgentActivity,
  CallFigures,
  Environment,
  PartHealth,
  QueuedRun,
  RunEnds,
  Trigger,
} from '@keelgate/shared/api';
import { fmtDuration } from '../../model-gateway/_components/analytics/chart-format';
import { toAmount } from '../../environments/_components/environment-size';

const GIB = 2 ** 30;

/** Host memory for people: "512 MB", "5.6 GB". */
export function memoryWords(bytes: number): string {
  if (bytes < GIB) return `${Math.round(bytes / 2 ** 20)} MB`;
  return `${Math.round((bytes / GIB) * 10) / 10} GB`;
}

/** "1 run", "3 runs", "1,204 runs". */
export const countOf = (n: number, one: string, many = `${one}s`): string =>
  `${n.toLocaleString('en-US')} ${n === 1 ? one : many}`;

/** "up 12%" against the previous period, or null when that has nothing to compare with. */
export function changeWords(now: number, before: number | undefined): string | null {
  if (before === undefined || before <= 0) return null;
  const change = Math.round(((now - before) / before) * 100);
  return change === 0 ? 'no change' : `${change > 0 ? 'up' : 'down'} ${Math.abs(change)}%`;
}

export const percent = (share: number): string => {
  const value = share * 100;
  // One decimal while it says something: a rate of 0.4% is not 0%.
  return `${value > 0 && value < 10 ? Number(value.toFixed(1)) : Math.round(value)}%`;
};

/** The part of the calls that failed, null without a call. */
export const errorRate = ({ requests, failed }: CallFigures): number | null =>
  requests > 0 ? failed / requests : null;

export const endedRuns = (e: RunEnds): number => e.completed + e.failed + e.budget_exhausted;

/** The part of an agent's ended runs that completed. */
export const successRate = (a: AgentActivity): number =>
  endedRuns(a) > 0 ? a.completed / endedRuns(a) : 0;

/** Runs that wait for the same, as one entry of the queue. */
export interface QueueGroup {
  key: string;
  /** In line, so the first is the next to start. */
  runs: QueuedRun[];
  /** Since when the one that waits longest does. */
  since: number;
}

/** What waits for one agent is told apart by the agent. Memory, a pause and a turn are the same for all. */
const SHARED_REASONS: readonly string[] = ['memory', 'paused', 'turn'];

/** The queue by what its runs wait for, the reason that holds the most first. */
export function queueGroups(queue: readonly QueuedRun[]): QueueGroup[] {
  const groups = new Map<string, QueueGroup>();
  for (const run of queue) {
    const key = SHARED_REASONS.includes(run.reason) ? run.reason : `${run.reason}:${run.agent.id}`;
    const since = Date.parse(run.since);
    const group = groups.get(key);
    if (!group) groups.set(key, { key, runs: [run], since });
    else {
      group.runs.push(run);
      group.since = Math.min(group.since, since);
    }
  }
  return [...groups.values()].sort((a, b) => b.runs.length - a.runs.length || a.since - b.since);
}

/** What the runs of a group have in common, as the title of its entry. */
export function queueTitle({ runs }: QueueGroup): string {
  const n = countOf(runs.length, 'run');
  const [waits, isAre] = runs.length === 1 ? ['waits', 'is'] : ['wait', 'are'];
  const first = runs[0]!;
  const agent = first.agent.name;
  switch (first.reason) {
    case 'memory':
      return `${n} ${waits} for memory`;
    case 'agent_limit':
      return `${n} of ${agent} ${waits} for its limit`;
    case 'agent_full':
      return `${n} ${waits} for room at ${agent}`;
    case 'container':
      return `${n} ${waits} for a container of ${agent}`;
    case 'agent_setup':
      return `${n} ${waits} for the setup of ${agent}`;
    case 'retry':
      return `${n} of ${agent} ${isAre} tried again`;
    case 'paused':
      return `${n} ${waits} for the pause to end`;
    default:
      return `${n} ${waits} for ${runs.length === 1 ? 'its' : 'their'} turn`;
  }
}

export interface DeliveryBucket {
  start: string;
  started: number;
  failed: number;
  skipped: number;
}

/** The outcomes of every trigger per slice of time. The API cuts the slices the same for all. */
export function deliveryBuckets(triggers: readonly Trigger[]): DeliveryBucket[] {
  const byStart = new Map<string, DeliveryBucket>();
  for (const { stats } of triggers)
    for (const b of stats?.buckets ?? []) {
      const sum = byStart.get(b.start) ?? { start: b.start, started: 0, failed: 0, skipped: 0 };
      sum.started += b.started;
      sum.failed += b.failed;
      sum.skipped += b.other;
      byStart.set(b.start, sum);
    }
  return [...byStart.values()].sort((a, b) => Date.parse(a.start) - Date.parse(b.start));
}

/**
 * Since when every delivery that a trigger tried to start work for failed: the start of the newest
 * slice of time with one, or null when something started in it.
 */
export function failingSince({ stats }: Trigger): string | null {
  const last = (stats?.buckets ?? []).filter((b) => b.started + b.failed > 0).at(-1);
  return last && last.started === 0 ? last.start : null;
}

/** What an environment's runs used of its memory, as far as it was measured. */
export interface SandboxRow {
  id: string;
  name: string;
  /** Null for an environment with too few measured runs. */
  peakBytes: number | null;
  limitBytes: number;
  runs: number;
  outOfMemory: number;
  /** Null when it could not be read. */
  failedSetups: number | null;
  suggestion: string | null;
}

/** The environments with something to say, those in trouble first. */
export function sandboxRows(environments: readonly Environment[]): SandboxRow[] {
  const share = (r: SandboxRow) =>
    r.peakBytes !== null && r.limitBytes > 0 ? r.peakBytes / r.limitBytes : 0;
  return environments
    .map((e): SandboxRow => {
      const gib = toAmount('memory', e.size.memory);
      return {
        id: e.id,
        name: e.name || e.slug,
        peakBytes: e.usage?.peak_memory_bytes ?? null,
        limitBytes: Number.isFinite(gib) ? gib * GIB : 0,
        runs: e.usage?.runs ?? 0,
        outOfMemory: e.usage?.out_of_memory_runs ?? 0,
        failedSetups: e.failed_setups ?? null,
        suggestion: e.usage?.suggestion?.reason ?? null,
      };
    })
    .filter((r) => r.peakBytes !== null || (r.failedSetups ?? 0) > 0)
    .sort(
      (a, b) =>
        b.outOfMemory - a.outOfMemory ||
        (b.failedSetups ?? 0) - (a.failedSetups ?? 0) ||
        share(b) - share(a),
    );
}

const PARTS: Record<string, string> = {
  identity: 'Sign-in and settings',
  policy: 'Policy',
  agents: 'Agents and runs',
  triggers: 'Triggers',
  models: 'Model gateway',
  tools: 'Tool gateway',
  egress: 'Egress proxy',
  events: 'Event log',
  skills: 'Skills and plugins',
  database: 'Database',
  cache: 'Cache',
};

export const partName = (id: string): string => PARTS[id] ?? id;

/** How a part answered, as a word with its dot. None claims that a part is down. */
export function partState({ status, latency_ms: ms }: PartHealth): {
  tone: 'healthy' | 'degraded' | 'error';
  words: string;
} {
  const took = ms === undefined ? '' : `, ${fmtDuration(ms)}`;
  switch (status) {
    case 'up':
      return { tone: 'healthy', words: `up${took}` };
    case 'slow':
      return { tone: 'degraded', words: `slow${took}` };
    case 'not_ready':
      return { tone: 'degraded', words: 'not ready' };
    default:
      return { tone: 'error', words: 'no answer' };
  }
}
