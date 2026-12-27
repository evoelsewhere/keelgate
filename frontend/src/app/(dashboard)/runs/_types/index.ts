// The Runs page's filters and how they become the run list's query.

import { isRunErrorCode, type RunErrorCode } from '@keelgate/lib/run-errors';
import { APP_ROUTES } from '@keelgate/lib/routing';
import type { AgentRunStats, RunState } from '@keelgate/shared/api';

/** Runs per page; keelgate-agents serves at most 200. */
export const RUNS_PAGE_SIZE = 50;

export type QuickFilter = 'all' | 'waiting' | 'active' | 'failed';

/** The state filters, in the order the page offers them, with the run states each keeps. */
export const STATE_FILTERS: { value: QuickFilter; label: string; states?: RunState[] }[] = [
  { value: 'all', label: 'All' },
  { value: 'waiting', label: 'Waiting', states: ['idle'] },
  { value: 'active', label: 'Running', states: ['pending', 'starting', 'active', 'completing'] },
  { value: 'failed', label: 'Failed', states: ['failed', 'budget_exhausted'] },
];

/** How a run ended, as a figure elsewhere counts it: narrower than a state filter, or across them. */
export type RunOutcome = 'failed' | 'ended';

/** What the page calls each outcome, and the run states it keeps in place of the state filter's. */
export const OUTCOMES: Record<RunOutcome, { label: string; states: RunState[] }> = {
  failed: { label: 'Failed, not stopped at a budget', states: ['failed'] },
  ended: {
    label: 'Completed, failed or stopped at a budget',
    states: ['completed', 'failed', 'budget_exhausted'],
  },
};

const isOutcome = (raw: string | null): raw is RunOutcome => raw === 'failed' || raw === 'ended';

/**
 * How many runs a state filter holds, from the run stats. The counts are of every run the viewer
 * may read: the stats take no other filter.
 */
export function runCount({ current }: AgentRunStats, quick: QuickFilter): number {
  const inState = (state: RunState) => current.by_state[state] ?? 0;
  switch (quick) {
    case 'waiting':
      return inState('idle');
    case 'active':
      return current.live;
    case 'failed':
      return inState('failed') + inState('budget_exhausted');
    case 'all':
      return current.total;
  }
}

/** Run sources as `trigger_kind` values; `none` is a run no trigger started. */
export const RUN_SOURCES = [
  { value: 'none', label: 'People' },
  { value: 'webhook', label: 'Webhooks' },
  { value: 'scheduled', label: 'Schedules' },
  { value: 'event', label: 'Events' },
] as const;

export type RunSourceFilter = (typeof RUN_SOURCES)[number]['value'];

export interface RunFilters {
  quick: QuickFilter;
  /**
   * Only runs the viewer started: in the console or the API, or through an integration trigger that
   * matched them.
   */
  mine: boolean;
  /** An agent type id, or null for every agent. */
  agentTypeId: string | null;
  source: RunSourceFilter | null;
  /** Search text, matched on the server against title, agent and starter. */
  query: string;
  /** Only runs that ended from this time on and before the other. Links to the page set them. */
  endedAfter: string | null;
  endedBefore: string | null;
  /** Only runs that failed for this reason. Links to the page set it. */
  error: RunErrorCode | null;
  /** Only runs that ended like this. Links to the page set it, and picking a state takes it away. */
  outcome: RunOutcome | null;
}

export const DEFAULT_RUN_FILTERS: RunFilters = {
  quick: 'all',
  mine: false,
  agentTypeId: null,
  source: null,
  query: '',
  endedAfter: null,
  endedBefore: null,
  error: null,
  outcome: null,
};

/** The filters no control of the page sets: they come with a link and can only be taken away. */
export const isPastOnly = ({ endedAfter, endedBefore, error, outcome }: RunFilters): boolean =>
  endedAfter !== null || endedBefore !== null || error !== null || outcome !== null;

/** The run list and stream query for the filters, without page params. */
export function runFilterParams(filters: RunFilters): URLSearchParams {
  const params = new URLSearchParams();
  const states = filters.outcome
    ? OUTCOMES[filters.outcome].states
    : STATE_FILTERS.find((f) => f.value === filters.quick)?.states;
  if (states) params.set('state', states.join(','));
  if (filters.mine) params.set('mine', 'true');
  if (filters.agentTypeId) params.set('agent_type_id', filters.agentTypeId);
  if (filters.source) params.set('trigger_kind', filters.source);
  const q = filters.query.trim();
  if (q) params.set('q', q);
  setPastOnly(params, filters);
  return params;
}

/** The API and the page's address name these filters the same. */
function setPastOnly(params: URLSearchParams, { endedAfter, endedBefore, error }: RunFilters) {
  if (endedAfter) params.set('ended_after', endedAfter);
  if (endedBefore) params.set('ended_before', endedBefore);
  if (error) params.set('error', error);
}

/** The query keys the Runs page owns. */
export const RUN_URL_KEYS = [
  'quick',
  'mine',
  'agent_type_id',
  'trigger_kind',
  'q',
  'ended_after',
  'ended_before',
  'error',
  'outcome',
] as const;

/** The filters as the Runs page's own query, with the API's names where they map. */
export function runFiltersToUrl(filters: RunFilters): URLSearchParams {
  const params = new URLSearchParams();
  if (filters.quick !== 'all') params.set('quick', filters.quick);
  if (filters.mine) params.set('mine', 'true');
  if (filters.agentTypeId) params.set('agent_type_id', filters.agentTypeId);
  if (filters.source) params.set('trigger_kind', filters.source);
  if (filters.query) params.set('q', filters.query);
  setPastOnly(params, filters);
  if (filters.outcome) params.set('outcome', filters.outcome);
  return params;
}

/** The address of the Runs page with these filters. */
export function runsHref(filters: Partial<RunFilters>): string {
  const query = runFiltersToUrl({ ...DEFAULT_RUN_FILTERS, ...filters }).toString();
  return query ? `${APP_ROUTES.runs}?${query}` : APP_ROUTES.runs;
}

/** A time of the address, null for none and for one that is no time. */
const timeIn = (raw: string | null) =>
  raw !== null && !Number.isNaN(Date.parse(raw)) ? new Date(raw).toISOString() : null;

/** The filters a Runs page query holds; an unknown quick filter or source reads as the default. */
export function runFiltersFromUrl(params: URLSearchParams): RunFilters {
  const quick = STATE_FILTERS.find((f) => f.value === params.get('quick'))?.value;
  const source = RUN_SOURCES.find((s) => s.value === params.get('trigger_kind'))?.value;
  const outcome = params.get('outcome');
  return {
    quick: quick ?? DEFAULT_RUN_FILTERS.quick,
    // `quick=mine` is how older links asked for the viewer's own runs.
    mine: params.get('mine') === 'true' || params.get('quick') === 'mine',
    agentTypeId: params.get('agent_type_id') || null,
    source: source ?? null,
    query: params.get('q') ?? '',
    endedAfter: timeIn(params.get('ended_after')),
    endedBefore: timeIn(params.get('ended_before')),
    error: isRunErrorCode(params.get('error')) ? (params.get('error') as RunErrorCode) : null,
    outcome: isOutcome(outcome) ? outcome : null,
  };
}
