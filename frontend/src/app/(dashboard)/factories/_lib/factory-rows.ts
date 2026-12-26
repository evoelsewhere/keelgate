// The factories as the rows of their list, and the figures above it.

import type { FactoryActivity, RepositoryImport } from '@keelgate/shared/api';
import type { TriggerRow } from '../../triggers/_types';
import {
  factoryState,
  factoryTriggers,
  inWork,
  waitsForReply,
  type StateWords,
} from './factory-words';

export interface FactoryRow {
  factory: RepositoryImport;
  state: StateWords;
  /** The slugs of its agents. */
  agents: string[];
  triggers: number;
  /** Undefined while they are read, null when they could not be. */
  figures: FactoryActivity | null | undefined;
}

export function factoryRow(
  factory: RepositoryImport,
  triggers: TriggerRow[] | null,
  figures: FactoryRow['figures'],
): FactoryRow {
  const of = (kind: 'agents' | 'triggers') => factory.items.filter((i) => i.kind === kind);
  return {
    factory,
    state: factoryState(factory, factoryTriggers(factory, triggers)),
    agents: of('agents').map((i) => i.name),
    triggers: of('triggers').length,
    figures,
  };
}

export type FactoryFilter = 'all' | 'working' | 'attention' | 'off';

/** The filters of the list, each with the rows it takes. */
export const FACTORY_FILTERS: Record<
  FactoryFilter,
  { label: string; takes: (row: FactoryRow) => boolean }
> = {
  all: { label: 'All', takes: () => true },
  working: { label: 'In work', takes: ({ figures }) => !!figures && inWork(figures) > 0 },
  attention: {
    label: 'Needs attention',
    takes: ({ state, figures }) =>
      state.tone === 'error' ||
      state.tone === 'degraded' ||
      (!!figures && waitsForReply(figures) > 0),
  },
  off: { label: 'Turned off', takes: ({ state }) => state.tone === 'idle' },
};

export function matchesFactory({ factory, agents }: FactoryRow, query: string): boolean {
  const q = query.toLowerCase();
  return [factory.name, factory.repository, factory.description ?? '', ...agents].some((text) =>
    text.toLowerCase().includes(q),
  );
}

export interface FactoryTotals {
  inWork: number;
  waiting: number;
  runs: number;
  sentBack: number;
  cost: number;
  /** Some factory did more than is counted. */
  capped: boolean;
  /** Factories whose figures are on their way, or could not be read. */
  loading: number;
  missing: number;
}

export function totalsOf(rows: readonly FactoryRow[]): FactoryTotals {
  const read = rows.flatMap((r) => r.figures ?? []);
  const sum = (of: (a: FactoryActivity) => number) => read.reduce((n, a) => n + of(a), 0);
  return {
    inWork: sum(inWork),
    waiting: sum(waitsForReply),
    runs: sum((a) => a.runs),
    sentBack: sum((a) => a.steps.reduce((n, s) => n + (s.sent_back ?? 0), 0)),
    cost: sum((a) => a.cost_usd),
    capped: read.some((a) => a.capped),
    loading: rows.filter((r) => r.figures === undefined).length,
    missing: rows.filter((r) => r.figures === null).length,
  };
}
