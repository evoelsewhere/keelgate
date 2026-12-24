// The agents that went on with a run's work, as the run's card and row name them. The API lists them
// with each page of runs. The stream sends new runs one by one, so what is known since then is added here.

import type { RunHandoff, RunWithAttribution } from '@keelgate/shared/api';

const at = (iso: string) => Date.parse(iso) || 0;

const toHandoff = (run: RunWithAttribution): RunHandoff => ({
  run_id: run.id,
  agent_slug: run.agent_slug ?? '',
  agent_name: run.agent_name ?? run.agent_slug ?? '',
  state: run.state,
  created_at: run.created_at,
});

/** The run in its newest copy. A stream message does not carry the handoffs, so the known ones stay. */
export const keepHandoffs = (
  next: RunWithAttribution,
  known: RunWithAttribution,
): RunWithAttribution =>
  next.handed_to || !known.handed_to ? next : { ...next, handed_to: known.handed_to };

/** One event can start two agents, which then work side by side. */
const sameDelivery = (a: RunWithAttribution, b: RunWithAttribution) =>
  Boolean(a.started_by?.delivery_id) && a.started_by?.delivery_id === b.started_by?.delivery_id;

/**
 * The runs that went on with the work of `run`, oldest first: those the API listed, and those of
 * `known` in the same chain that came after it. A later run that a person started begins new work,
 * and what follows it belongs to that one.
 */
export function handoffsOf(
  run: RunWithAttribution,
  known: readonly RunWithAttribution[],
): RunHandoff[] {
  const byId = new Map((run.handed_to ?? []).map((h) => [h.run_id, h]));
  if (!run.link_chain_id) return [...byId.values()];
  const later = known.filter(
    (r) =>
      r.link_chain_id === run.link_chain_id &&
      r.id !== run.id &&
      at(r.created_at) >= at(run.created_at),
  );
  const next = Math.min(...later.filter((r) => !r.handed_over).map((r) => at(r.created_at)));
  for (const r of later)
    if (r.handed_over && !sameDelivery(run, r) && at(r.created_at) < next)
      byId.set(r.id, toHandoff(r));
  return [...byId.values()].sort((a, b) => at(a.created_at) - at(b.created_at));
}

/** One agent of the trail. An agent whose runs follow each other stands once, with its last run. */
export interface TrailStep {
  runId: string;
  slug: string;
  name: string;
  working: boolean;
}

const WORKING = ['pending', 'starting', 'active', 'completing'];

/** The agents of the handoffs in order. */
export function trailOf(handoffs: readonly RunHandoff[]): TrailStep[] {
  const steps: TrailStep[] = [];
  for (const h of handoffs) {
    const step = {
      runId: h.run_id,
      slug: h.agent_slug,
      name: h.agent_name || h.agent_slug,
      working: WORKING.includes(h.state),
    };
    if (steps.at(-1)?.slug === step.slug) steps[steps.length - 1] = step;
    else steps.push(step);
  }
  return steps;
}
