import type { RunLinkChainResponse, RunWithAttribution } from '@keelgate/shared/api';
import { fmtUsd, plural } from '@keelgate/utils';
import { clockOf } from './run-view';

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
  current: boolean;
  /** What the run cost so far: "$0.42". Null when the server does not say. */
  cost: string | null;
}

/** The runs of the chain that went on with the open run's work, oldest first. */
export function handedOnTo(runs: RunWithAttribution[], currentId: string): ChainRun[] {
  const ids = new Set(runs.find((r) => r.id === currentId)?.handed_to?.map((h) => h.run_id) ?? []);
  return chainRunsOf(runs, currentId).filter((r) => ids.has(r.id));
}

/** The chain's runs in the order the API returns them, oldest first, the open run marked current. */
export function chainRunsOf(runs: RunWithAttribution[], currentId: string): ChainRun[] {
  return runs.map((r) => ({
    id: r.id,
    slug: r.agent_slug ?? '',
    label: r.agent_name || r.agent_slug || `Run ${r.id.slice(0, 8)}`,
    meta: clockOf(r.created_at),
    running: r.state === 'active' || r.state === 'starting',
    failed: r.state === 'failed',
    current: r.id === currentId,
    cost: r.usage ? fmtUsd(r.usage.cost_usd) : null,
  }));
}

/** What the chain's runs cost together, of those the viewer may read. */
export interface ChainTotal {
  /** "Total, 6 runs" */
  label: string;
  /** "$12.40" */
  cost: string;
  /** Says that the total leaves out runs the viewer may not read. */
  note: string | null;
}

/** The chain's total as the pane shows it. Null from an older server, and for a run on its own. */
export function chainTotalOf(total: RunLinkChainResponse['total']): ChainTotal | null {
  if (!total || (total.runs < 2 && !total.others_hidden)) return null;
  return {
    label: `Total, ${plural(total.runs, 'run', 'runs')}`,
    cost: fmtUsd(total.cost_usd),
    note: total.others_hidden ? 'Of the runs you may see. Others are hidden.' : null,
  };
}
