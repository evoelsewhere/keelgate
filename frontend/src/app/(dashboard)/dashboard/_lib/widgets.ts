// The widgets the dashboard can hold, and the rules that arrange them. Pure, so the page and the
// tests share them.

import { isEntryVisible } from '../../_utils/nav-layout';
import type {
  DashboardPeriod,
  DashboardPreset,
  PlacedWidget,
  WidgetSize,
} from '../../_preferences/preferences.schema';

/**
 * The widgets by id. An id is stored in people's preferences, so it is never changed or used again
 * for another widget.
 */
export type WidgetId =
  | 'overview'
  | 'attention'
  | 'live'
  | 'spend'
  | 'spend-agents'
  | 'spend-models'
  | 'recent'
  | 'results'
  | 'triggers'
  | 'events'
  | 'budgets'
  | 'integrations'
  | 'my-usage'
  | 'run-trend'
  | 'failures'
  | 'queue'
  | 'capacity'
  | 'model-health'
  | 'model-failures'
  | 'agent-health'
  | 'sandboxes'
  | 'services'
  | 'factories';

export interface WidgetInfo {
  id: WidgetId;
  title: string;
  /** What it answers, for the list a person adds it from. */
  description: string;
  size: WidgetSize;
  /** The set of new widgets it came with. People who arranged their own are told once of each set. */
  since?: number;
  requiredScope?: string;
  /** Another scope that shows it, also when the viewer holds only one below it. */
  orWithin?: string;
  allowNarrowerScope?: boolean;
}

/** What the widgets about how things run need, beyond the runs a person may read. */
const ANALYTICS = { requiredScope: 'platform:analytics:read' } as const;
const HOST = { requiredScope: 'agents:environments:read' } as const;

const USAGE = { requiredScope: 'agents:usage:read', allowNarrowerScope: true } as const;

/** Every widget, in the order the list to add them from has. */
export const WIDGETS: readonly WidgetInfo[] = [
  {
    id: 'overview',
    title: 'At a glance',
    description: 'Runs waiting, running and finished, how long they take, and spend.',
    size: 'full',
  },
  {
    id: 'attention',
    title: 'Needs attention',
    description: 'Runs that wait or failed, and triggers, integrations and budgets in trouble.',
    size: 'half',
  },
  {
    id: 'live',
    title: 'Running now',
    description: 'What your agents are working on at this moment.',
    size: 'half',
  },
  {
    id: 'spend',
    title: 'Spend over time',
    description: 'What agents spent on models, across the period.',
    size: 'half',
    ...USAGE,
  },
  {
    id: 'spend-agents',
    title: 'Spend by agent',
    description: 'The agents that spent the most.',
    size: 'half',
    ...USAGE,
  },
  {
    id: 'recent',
    title: 'Recent runs',
    description: 'The newest runs of every agent.',
    size: 'half',
  },
  {
    id: 'results',
    title: 'Run results',
    description: 'How many runs completed or failed, and how long they took.',
    size: 'half',
  },
  {
    id: 'triggers',
    title: 'Triggers',
    description: 'Deliveries over time, how fast they start runs, and triggers that keep failing.',
    size: 'half',
    requiredScope: 'triggers:read',
  },
  {
    id: 'events',
    title: 'Latest events',
    description: 'What happened across the platform and who did it.',
    size: 'half',
    requiredScope: 'events:read',
  },
  {
    id: 'spend-models',
    title: 'Spend by model',
    description: 'The models that cost the most.',
    size: 'half',
    ...USAGE,
  },
  {
    id: 'budgets',
    title: 'Agent budgets',
    description: 'How close each agent is to its limit.',
    size: 'half',
    ...USAGE,
  },
  {
    id: 'integrations',
    title: 'Integrations',
    description: 'What is connected and whether it works.',
    size: 'half',
    requiredScope: 'platform:integrations:read',
  },
  {
    id: 'my-usage',
    title: 'My usage',
    description: 'Your own requests, tokens, spend and monthly limit.',
    size: 'half',
  },
  {
    id: 'run-trend',
    title: 'Runs over time',
    description: 'How many runs completed, failed or stopped at a budget, across the period.',
    size: 'half',
    since: 1,
  },
  {
    id: 'failures',
    title: 'Why runs failed',
    description: 'The reasons runs recorded, how often, and the agents they hit.',
    size: 'half',
    since: 1,
  },
  {
    id: 'queue',
    title: 'Queue',
    description: 'How many runs wait, for how long and for what.',
    size: 'half',
    since: 1,
  },
  {
    id: 'agent-health',
    title: 'Agent health',
    description: 'Success rate, duration and spend of each agent, the most failures first.',
    size: 'full',
    since: 1,
  },
  {
    id: 'capacity',
    title: 'Capacity',
    description: 'The memory agents may hold on the host, what is free and who holds the rest.',
    size: 'half',
    since: 1,
    ...HOST,
  },
  {
    id: 'sandboxes',
    title: 'Sandbox use',
    description: 'Peak memory against the limit of each environment, and setups that fail.',
    size: 'half',
    since: 1,
    ...HOST,
  },
  {
    id: 'model-health',
    title: 'Model health',
    description: 'Requests, error rate, latency and cache hit rate, and the models worst now.',
    size: 'full',
    since: 1,
    ...ANALYTICS,
  },
  {
    id: 'model-failures',
    title: 'Failed model calls',
    description: 'Why model calls failed, and with which models.',
    size: 'half',
    since: 1,
    ...ANALYTICS,
  },
  {
    id: 'services',
    title: 'Services',
    description: "Whether the platform's own services, database and event log answer.",
    size: 'half',
    since: 1,
    requiredScope: 'platform:settings:read',
  },
  {
    id: 'factories',
    title: 'Factories',
    description: 'The tickets each factory works on, what waits for a reply, and what it costs.',
    size: 'full',
    since: 1,
    requiredScope: 'agents:types:read',
    orWithin: 'factories:read',
  },
];

const BY_ID: ReadonlyMap<string, WidgetInfo> = new Map(WIDGETS.map((w) => [w.id, w]));

/** The arrangements the dashboard comes with, each in its order. */
const ARRANGEMENTS: Record<DashboardPreset, readonly WidgetId[]> = {
  overview: [
    'overview',
    'attention',
    'live',
    'factories',
    'run-trend',
    'queue',
    'spend',
    'spend-agents',
    'model-health',
    'recent',
    'results',
    'triggers',
    'events',
  ],
  operations: [
    'overview',
    'queue',
    'capacity',
    'run-trend',
    'failures',
    'model-health',
    'model-failures',
    'services',
    'agent-health',
    'triggers',
    'sandboxes',
    'factories',
    'attention',
    'live',
  ],
};

export const PRESETS: readonly { value: DashboardPreset; label: string }[] = [
  { value: 'overview', label: 'Overview' },
  { value: 'operations', label: 'Operations' },
];

export const presetWidgets = (preset: DashboardPreset): PlacedWidget[] =>
  ARRANGEMENTS[preset].map((id) => ({ id, size: BY_ID.get(id)!.size }));

/** The newest set of widgets there is. */
export const NEWEST_SET = Math.max(...WIDGETS.map((w) => w.since ?? 0));

/** The widgets that a person who arranged their own has not been told of and can add. */
export function untoldWidgets(
  placed: readonly PlacedWidget[],
  toldOf: number,
  scopes: readonly string[],
): WidgetInfo[] {
  return availableWidgets(placed, scopes).filter((w) => (w.since ?? 0) > toldOf);
}

export interface ShownWidget {
  info: WidgetInfo;
  size: WidgetSize;
}

/** The placed widgets that exist and that the scopes cover, in order. */
export function shownWidgets(
  placed: readonly PlacedWidget[],
  scopes: readonly string[],
): ShownWidget[] {
  return placed.flatMap(({ id, size }) => {
    const info = BY_ID.get(id);
    return info && isEntryVisible(info, scopes) ? [{ info, size }] : [];
  });
}

/** The widgets the scopes cover that are not placed. */
export function availableWidgets(
  placed: readonly PlacedWidget[],
  scopes: readonly string[],
): WidgetInfo[] {
  const ids = new Set(placed.map((w) => w.id));
  return WIDGETS.filter((w) => !ids.has(w.id) && isEntryVisible(w, scopes));
}

/** Puts a widget in the place of another: before it when moving up, after it when moving down. */
export function moveWidget(
  placed: readonly PlacedWidget[],
  id: string,
  targetId: string,
): PlacedWidget[] {
  const from = placed.findIndex((w) => w.id === id);
  const to = placed.findIndex((w) => w.id === targetId);
  if (from === -1 || to === -1 || from === to) return [...placed];
  const next = placed.filter((w) => w.id !== id);
  next.splice(to, 0, placed[from]!);
  return next;
}

export function addWidget(placed: readonly PlacedWidget[], id: WidgetId): PlacedWidget[] {
  const info = BY_ID.get(id);
  if (!info || placed.some((w) => w.id === id)) return [...placed];
  return [...placed, { id, size: info.size }];
}

export function removeWidget(placed: readonly PlacedWidget[], id: string): PlacedWidget[] {
  return placed.filter((w) => w.id !== id);
}

export function resizeWidget(placed: readonly PlacedWidget[], id: string): PlacedWidget[] {
  return placed.map((w) => (w.id === id ? { ...w, size: w.size === 'full' ? 'half' : 'full' } : w));
}

/** The longest window trigger stats cover is 7 days. */
export const triggerWindow = (period: DashboardPeriod): '24h' | '7d' =>
  period === '24h' ? '24h' : '7d';

/** A person's own usage is counted over 7, 30 or 90 days. */
export const usageDays = (period: DashboardPeriod): 7 | 30 | 90 =>
  period === '30d' ? 30 : period === '90d' ? 90 : 7;
