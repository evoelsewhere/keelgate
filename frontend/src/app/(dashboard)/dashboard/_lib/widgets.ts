// The widgets the dashboard can hold, and the rules that arrange them. Pure, so the page and the
// tests share them.

import { isEntryVisible } from '../../_utils/nav-layout';
import type {
  DashboardPeriod,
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
  | 'my-usage';

export interface WidgetInfo {
  id: WidgetId;
  title: string;
  /** What it answers, for the list a person adds it from. */
  description: string;
  size: WidgetSize;
  /** Part of the dashboard of a person who has not arranged their own. */
  standard: boolean;
  requiredScope?: string;
  allowNarrowerScope?: boolean;
}

const USAGE = { requiredScope: 'agents:usage:read', allowNarrowerScope: true } as const;

/** Every widget. The standard ones are in the order the default dashboard shows them. */
export const WIDGETS: readonly WidgetInfo[] = [
  {
    id: 'overview',
    title: 'At a glance',
    description: 'Runs waiting, running and finished, how long they take, and spend.',
    size: 'full',
    standard: true,
  },
  {
    id: 'attention',
    title: 'Needs attention',
    description: 'Runs that wait or failed, and triggers, integrations and budgets in trouble.',
    size: 'half',
    standard: true,
  },
  {
    id: 'live',
    title: 'Running now',
    description: 'What your agents are working on at this moment.',
    size: 'half',
    standard: true,
  },
  {
    id: 'spend',
    title: 'Spend over time',
    description: 'What agents spent on models, across the period.',
    size: 'half',
    standard: true,
    ...USAGE,
  },
  {
    id: 'spend-agents',
    title: 'Spend by agent',
    description: 'The agents that spent the most.',
    size: 'half',
    standard: true,
    ...USAGE,
  },
  {
    id: 'recent',
    title: 'Recent runs',
    description: 'The newest runs of every agent.',
    size: 'half',
    standard: true,
  },
  {
    id: 'results',
    title: 'Run results',
    description: 'How many runs completed or failed, and how long they took.',
    size: 'half',
    standard: true,
  },
  {
    id: 'triggers',
    title: 'Triggers',
    description: 'Deliveries received, runs started, and the busiest triggers.',
    size: 'half',
    standard: true,
    requiredScope: 'triggers:read',
  },
  {
    id: 'events',
    title: 'Latest events',
    description: 'What happened across the platform and who did it.',
    size: 'half',
    standard: true,
    requiredScope: 'events:read',
  },
  {
    id: 'spend-models',
    title: 'Spend by model',
    description: 'The models that cost the most.',
    size: 'half',
    standard: false,
    ...USAGE,
  },
  {
    id: 'budgets',
    title: 'Agent budgets',
    description: 'How close each agent is to its limit.',
    size: 'half',
    standard: false,
    ...USAGE,
  },
  {
    id: 'integrations',
    title: 'Integrations',
    description: 'What is connected and whether it works.',
    size: 'half',
    standard: false,
    requiredScope: 'platform:integrations:read',
  },
  {
    id: 'my-usage',
    title: 'My usage',
    description: 'Your own requests, tokens, spend and monthly limit.',
    size: 'half',
    standard: false,
  },
];

const BY_ID: ReadonlyMap<string, WidgetInfo> = new Map(WIDGETS.map((w) => [w.id, w]));

/** The default arrangement. */
export const DEFAULT_WIDGETS: readonly PlacedWidget[] = WIDGETS.filter((w) => w.standard).map(
  ({ id, size }) => ({ id, size }),
);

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
