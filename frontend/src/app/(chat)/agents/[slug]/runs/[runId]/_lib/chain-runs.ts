import type { RunLinkChainResponse, RunState, RunWithAttribution } from '@keelgate/shared/api';
import { fmtUsd, plural } from '@keelgate/utils';
import { clockOf, formatMinutes } from './run-view';

/** What became of a run, in a word or two. */
export interface RunOutcomeWords {
  words: string;
  /** `open` is a run that is not over. */
  tone: 'good' | 'bad' | 'open' | 'quiet';
  /** It ended before its work was done. */
  cut: boolean;
}

const OUTCOMES: Record<RunState, RunOutcomeWords> = {
  pending: { words: 'Queued', tone: 'quiet', cut: false },
  starting: { words: 'Starting', tone: 'open', cut: false },
  active: { words: 'Working', tone: 'open', cut: false },
  completing: { words: 'Finishing', tone: 'open', cut: false },
  idle: { words: 'Waiting', tone: 'quiet', cut: false },
  completed: { words: 'Completed', tone: 'good', cut: false },
  failed: { words: 'Failed', tone: 'bad', cut: true },
  budget_exhausted: { words: 'Budget spent', tone: 'bad', cut: true },
  terminated: { words: 'Stopped', tone: 'bad', cut: true },
};

/** One run of the open run's link chain, for the sessions pane and the rail. */
export interface ChainRun {
  id: string;
  /** The agent's slug, for the run's page. */
  slug: string;
  /** The agent's name. The runs of a chain often share a summary, so the agent tells them apart. */
  label: string;
  /** When it started, as the header writes it: "19:06". The runs of a chain start minutes apart. */
  meta: string;
  running: boolean;
  /** The run ended in failure. */
  failed: boolean;
  outcome: RunOutcomeWords;
  /** How long it ran, up to now for one at work. Null for one that has not started. */
  spanMs: number | null;
  current: boolean;
  /** What the run cost so far: "$0.42". Null when the server does not say. */
  cost: string | null;
}

/** The runs of the chain that went on with the open run's work, oldest first. */
export function handedOnTo(runs: RunWithAttribution[], currentId: string): ChainRun[] {
  const ids = new Set(runs.find((r) => r.id === currentId)?.handed_to?.map((h) => h.run_id) ?? []);
  return chainRunsOf(runs, currentId).filter((r) => ids.has(r.id));
}

const AT_WORK: ReadonlySet<RunState> = new Set(['starting', 'active', 'completing']);

/** A run that waits, or that ended without its time recorded, did its last work when it was last updated. */
function spanOf(r: RunWithAttribution, now: number): number | null {
  if (r.state === 'pending') return null;
  const start = Date.parse(r.started_at ?? r.created_at);
  const ms = (AT_WORK.has(r.state) ? now : Date.parse(r.completed_at ?? r.updated_at)) - start;
  return Number.isNaN(ms) ? null : Math.max(0, ms);
}

/** The chain's runs in the order the API returns them, oldest first, the open run marked current. */
export function chainRunsOf(
  runs: RunWithAttribution[],
  currentId: string,
  now = Date.now(),
): ChainRun[] {
  return runs.map((r) => ({
    id: r.id,
    slug: r.agent_slug ?? '',
    label: r.agent_name || r.agent_slug || `Run ${r.id.slice(0, 8)}`,
    meta: clockOf(r.created_at),
    running: r.state === 'active' || r.state === 'starting',
    failed: r.state === 'failed',
    outcome: OUTCOMES[r.state],
    spanMs: spanOf(r, now),
    current: r.id === currentId,
    cost: r.usage ? fmtUsd(r.usage.cost_usd) : null,
  }));
}

/** What the chain's runs took together, of those the viewer may read. */
export interface ChainTotal {
  /** "6 runs, 5h 02m, $12.40" */
  words: string;
  /** Says that the total leaves out runs the viewer may not read. */
  note: string | null;
}

/** The chain's total as the pane shows it. Null from an older server, and for a run on its own. */
export function chainTotalOf(
  total: RunLinkChainResponse['total'],
  runs: ChainRun[] = [],
): ChainTotal | null {
  if (!total || (total.runs < 2 && !total.others_hidden)) return null;
  const spanMs = runs.reduce((sum, r) => sum + (r.spanMs ?? 0), 0);
  return {
    words: [
      plural(total.runs, 'run', 'runs'),
      spanMs > 0 && formatMinutes(spanMs),
      fmtUsd(total.cost_usd),
    ]
      .filter(Boolean)
      .join(', '),
    note: total.others_hidden ? 'Of the runs you may see. Others are hidden.' : null,
  };
}
