import { describe, expect, it } from 'vitest';
import {
  DEFAULT_RUN_FILTERS,
  runFilterParams,
  runFiltersFromUrl,
  runFiltersToUrl,
  runFigures,
  type RunFilters,
} from '.';
import type { AgentRunStats } from '@keelgate/shared/api';

describe('Runs page URL', () => {
  it('round-trips every filter', () => {
    const filters: RunFilters = {
      quick: 'failed',
      mine: true,
      agentTypeId: 'agt_1',
      source: 'scheduled',
      query: 'retry',
    };
    const url = runFiltersToUrl(filters);
    expect(url.toString()).toBe(
      'quick=failed&mine=true&agent_type_id=agt_1&trigger_kind=scheduled&q=retry',
    );
    expect(runFiltersFromUrl(url)).toEqual(filters);
  });

  it('reads an older quick=mine link as my runs in every state', () => {
    const filters = runFiltersFromUrl(new URLSearchParams('quick=mine'));
    expect(filters).toEqual({ ...DEFAULT_RUN_FILTERS, mine: true });
    expect(runFiltersToUrl(filters).toString()).toBe('mine=true');
  });

  it('writes nothing for the defaults and reads unknown values as the defaults', () => {
    expect(runFiltersToUrl(DEFAULT_RUN_FILTERS).toString()).toBe('');
    expect(runFiltersFromUrl(new URLSearchParams('quick=nope&trigger_kind=nope'))).toEqual(
      DEFAULT_RUN_FILTERS,
    );
  });
});

const query = (patch: Partial<RunFilters>) =>
  runFilterParams({ ...DEFAULT_RUN_FILTERS, ...patch }).toString();

const stats = (current: Partial<AgentRunStats['current']>): AgentRunStats => ({
  total: 0,
  triggered: 0,
  completed: 0,
  failed: 0,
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
    total: 0,
    by_state: {},
    live: 0,
    live_by_agent_type: {},
    longest_live_ms: 0,
    ...current,
  },
});

describe('runFigures', () => {
  it('counts what each filter shows', () => {
    const figures = runFigures(
      stats({
        total: 148,
        by_state: { idle: 3, failed: 9, budget_exhausted: 2, completed: 130 },
        live: 4,
        longest_live_ms: 29 * 60_000 + 12_000,
      }),
    );
    expect(figures).toEqual({
      waiting: { value: 3, hint: 'need a reply' },
      active: { value: 4, hint: 'longest 29m' },
      failed: { value: 11 },
      all: { value: 148 },
    });
  });

  it('says when nothing is running', () => {
    expect(runFigures(stats({})).active).toEqual({ value: 0, hint: 'nothing running' });
    expect(runFigures(stats({})).waiting.value).toBe(0);
  });
});

describe('runFilterParams', () => {
  it.each([
    ['all', ''],
    ['waiting', 'state=idle'],
    ['active', 'state=pending%2Cstarting%2Cactive%2Ccompleting'],
    ['failed', 'state=failed%2Cbudget_exhausted'],
  ] as const)('sends the %s quick filter as %j', (quick, expected) => {
    expect(query({ quick })).toBe(expected);
  });

  it('sends mine together with a state', () => {
    expect(query({ quick: 'failed', mine: true })).toBe(
      'state=failed%2Cbudget_exhausted&mine=true',
    );
    expect(query({ mine: true })).toBe('mine=true');
  });

  it('sends the agent, the source and the trimmed search', () => {
    expect(query({ agentTypeId: 'agt_1', source: 'none', query: '  retry  ' })).toBe(
      'agent_type_id=agt_1&trigger_kind=none&q=retry',
    );
  });

  it('sends no search for blank text', () => {
    expect(query({ query: '   ' })).toBe('');
  });
});
