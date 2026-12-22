// The Runs page's filters and how they become the run list's query.

import type { AgentRunStats, RunState } from '@keelgate/shared/api';
import { formatDuration } from '../../agents/_types';

/** Runs per page; keelgate-agents serves at most 200. */
export const RUNS_PAGE_SIZE = 50;

export type QuickFilter = 'all' | 'waiting' | 'active' | 'failed';

/** The state filters, in the order of the figures above the list, with the run states each keeps. */
export const QUICK_FILTERS: { value: QuickFilter; label: string; states?: RunState[] }[] = [
  { value: 'waiting', label: 'Waiting', states: ['idle'] },
  { value: 'active', label: 'Running', states: ['pending', 'starting', 'active', 'completing'] },
  { value: 'failed', label: 'Failed', states: ['failed', 'budget_exhausted'] },
  { value: 'all', label: 'All runs' },
];

export interface RunFigure {
  value: number;
  hint?: string;
}

/**
 * What each state filter counts, from the run stats. The counts are of every run the viewer may
 * read: the stats take no other filter.
 */
export function runFigures(stats: AgentRunStats): Record<QuickFilter, RunFigure> {
  const { current } = stats;
  const inState = (state: RunState) => current.by_state[state] ?? 0;
  return {
    waiting: { value: inState('idle'), hint: 'need a reply' },
    active: {
      value: current.live,
      hint:
        current.live > 0 ? `longest ${wholeMinutes(current.longest_live_ms)}` : 'nothing running',
    },
    failed: { value: inState('failed') + inState('budget_exhausted') },
    all: { value: current.total },
  };
}

/** A duration without its seconds once it has minutes: the count is read every half minute. */
const wholeMinutes = (ms: number) => formatDuration(ms).replace(/m \d+s$/, 'm');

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
}

export const DEFAULT_RUN_FILTERS: RunFilters = {
  quick: 'all',
  mine: false,
  agentTypeId: null,
  source: null,
  query: '',
};

/** The run list and stream query for the filters, without page params. */
export function runFilterParams(filters: RunFilters): URLSearchParams {
  const params = new URLSearchParams();
  const states = QUICK_FILTERS.find((f) => f.value === filters.quick)?.states;
  if (states) params.set('state', states.join(','));
  if (filters.mine) params.set('mine', 'true');
  if (filters.agentTypeId) params.set('agent_type_id', filters.agentTypeId);
  if (filters.source) params.set('trigger_kind', filters.source);
  const q = filters.query.trim();
  if (q) params.set('q', q);
  return params;
}

/** The query keys the Runs page owns. */
export const RUN_URL_KEYS = ['quick', 'mine', 'agent_type_id', 'trigger_kind', 'q'] as const;

/** The filters as the Runs page's own query, with the API's names where they map. */
export function runFiltersToUrl(filters: RunFilters): URLSearchParams {
  const params = new URLSearchParams();
  if (filters.quick !== 'all') params.set('quick', filters.quick);
  if (filters.mine) params.set('mine', 'true');
  if (filters.agentTypeId) params.set('agent_type_id', filters.agentTypeId);
  if (filters.source) params.set('trigger_kind', filters.source);
  if (filters.query) params.set('q', filters.query);
  return params;
}

/** The filters a Runs page query holds; an unknown quick filter or source reads as the default. */
export function runFiltersFromUrl(params: URLSearchParams): RunFilters {
  const quick = QUICK_FILTERS.find((f) => f.value === params.get('quick'))?.value;
  const source = RUN_SOURCES.find((s) => s.value === params.get('trigger_kind'))?.value;
  return {
    quick: quick ?? DEFAULT_RUN_FILTERS.quick,
    // `quick=mine` is how older links asked for the viewer's own runs.
    mine: params.get('mine') === 'true' || params.get('quick') === 'mine',
    agentTypeId: params.get('agent_type_id') || null,
    source: source ?? null,
    query: params.get('q') ?? '',
  };
}
