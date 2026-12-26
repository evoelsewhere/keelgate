/**
 * preferences.schema.ts
 *
 * Canonical `UserPreferences` type and hardcoded defaults for all v1 preference
 * keys. This file is the sole source of truth for what constitutes a valid
 * preferences document. The backend is schema-agnostic — it stores and returns
 * the document as-is. Missing keys always fall back to the defaults defined here.
 *
 * Serialisation rule: only keys whose values differ from PREFERENCE_DEFAULTS are
 * included in PUT payloads (sparse document). Call `serializeSparse()` to produce
 * the PUT body.
 */

// ── Types ─────────────────────────────────────────────────────────────────────

export type PeriodValue = '7d' | '30d' | '90d';
export type PageSize = 10 | 25 | 50 | 100;

/** How a person has left the console's sidebar. */
export interface SidebarPreferences {
  /** The sidebar is folded to its icon rail on wide screens. */
  collapsed: boolean;
  /** The full sidebar's width in pixels, as the person dragged it. */
  width: number;
}

/** How wide a person has dragged the panes beside a run, in pixels. */
export interface RunPanesPreferences {
  /** The runs on the left, also on the chat page. */
  runs: number;
  /** The run's details on the right. */
  details: number;
}

/** The periods the dashboard's figures over time can cover. */
export type DashboardPeriod = '24h' | '7d' | '30d' | '90d';
export type WidgetSize = 'half' | 'full';
/** The arrangements the dashboard comes with. */
export type DashboardPreset = 'overview' | 'operations';

/** One widget a person placed, by its id in the dashboard's catalogue. */
export interface PlacedWidget {
  id: string;
  size: WidgetSize;
}

export interface DashboardPreferences {
  period: DashboardPeriod;
  /** The arrangement that is shown while `widgets` is null. */
  preset: DashboardPreset;
  /** The widgets in order, or null while the person keeps the preset. An empty list is a choice. */
  widgets: PlacedWidget[] | null;
  /** The last set of new widgets that a person who arranged their own was told about. */
  toldOf: number;
}

export interface UserPreferences {
  sidebar: SidebarPreferences;
  runPanes: RunPanesPreferences;
  dashboard: DashboardPreferences;
  tables: {
    /** Default rows-per-page applied to all paginated tables. */
    defaultPageSize: PageSize;
    /** Per-table column visibility: Record<tableId, Record<columnId, visible>>. */
    columns: Record<string, Record<string, boolean>>;
  };
  analytics: {
    /** Default time window for model gateway analytics dashboards. */
    defaultPeriod: PeriodValue;
  };
  myUsage: {
    /** Default time window for the /my-usage page. */
    defaultPeriod: PeriodValue;
  };
  modelGateway: {
    /** IDs of models the user has favourited on the /models page. */
    favouriteModels: string[];
  };
  skills: {
    /** `marketplace:path` keys of the skills the user has favourited in the library. */
    favouriteSkills: string[];
  };
  setup: {
    /** The person closed the open steps of a new install on the dashboard. */
    stepsDismissed: boolean;
  };
}

// ── Defaults ──────────────────────────────────────────────────────────────────

/** How narrow and how wide the sidebar can be dragged, in pixels. */
export const SIDEBAR_WIDTH = { min: 200, max: 420, default: 240 };

export const SIDEBAR_DEFAULTS: SidebarPreferences = {
  collapsed: false,
  width: SIDEBAR_WIDTH.default,
};

/**
 * The limits of each pane beside a run. Both at their widest leave a page of 1280 px, the narrowest
 * that shows the two, 480 px for the run.
 */
export const RUN_PANE_WIDTH = {
  runs: { min: 200, max: 360, default: 248 },
  details: { min: 260, max: 440, default: 304 },
};

export const RUN_PANES_DEFAULTS: RunPanesPreferences = {
  runs: RUN_PANE_WIDTH.runs.default,
  details: RUN_PANE_WIDTH.details.default,
};

export const DASHBOARD_DEFAULTS: DashboardPreferences = {
  period: '7d',
  preset: 'overview',
  widgets: null,
  toldOf: 0,
};

export const PREFERENCE_DEFAULTS: UserPreferences = {
  sidebar: SIDEBAR_DEFAULTS,
  runPanes: RUN_PANES_DEFAULTS,
  dashboard: DASHBOARD_DEFAULTS,
  tables: {
    defaultPageSize: 25,
    columns: {},
  },
  analytics: {
    defaultPeriod: '7d',
  },
  myUsage: {
    defaultPeriod: '7d',
  },
  modelGateway: {
    favouriteModels: [],
  },
  skills: {
    favouriteSkills: [],
  },
  setup: {
    stepsDismissed: false,
  },
};

// ── Helpers ───────────────────────────────────────────────────────────────────

/**
 * Merge a partial stored document with the hardcoded defaults.
 * Missing keys fall back to defaults; unknown keys in `stored` are ignored.
 */
export function mergeWithDefaults(stored: Record<string, unknown>): UserPreferences {
  const tables = (stored.tables as Partial<UserPreferences['tables']> | undefined) ?? {};
  const analytics = (stored.analytics as Partial<UserPreferences['analytics']> | undefined) ?? {};
  const myUsage = (stored.myUsage as Partial<UserPreferences['myUsage']> | undefined) ?? {};
  const modelGateway =
    (stored.modelGateway as Partial<UserPreferences['modelGateway']> | undefined) ?? {};
  const skills = (stored.skills as Partial<UserPreferences['skills']> | undefined) ?? {};

  return {
    sidebar: mergeSidebar(stored.sidebar),
    runPanes: mergeRunPanes(stored.runPanes),
    dashboard: mergeDashboard(stored.dashboard),
    tables: {
      defaultPageSize: isValidPageSize(tables.defaultPageSize)
        ? tables.defaultPageSize
        : PREFERENCE_DEFAULTS.tables.defaultPageSize,
      columns:
        typeof tables.columns === 'object' && tables.columns !== null
          ? Object.fromEntries(
              Object.entries(tables.columns as Record<string, unknown>)
                .filter(([, v]) => typeof v === 'object' && v !== null)
                .map(([tableId, v]) => [
                  tableId,
                  Object.fromEntries(
                    Object.entries(v as Record<string, unknown>).filter(
                      (e): e is [string, boolean] => typeof e[1] === 'boolean',
                    ),
                  ),
                ]),
            )
          : PREFERENCE_DEFAULTS.tables.columns,
    },
    analytics: {
      defaultPeriod: isValidPeriod(analytics.defaultPeriod)
        ? analytics.defaultPeriod
        : PREFERENCE_DEFAULTS.analytics.defaultPeriod,
    },
    myUsage: {
      defaultPeriod: isValidPeriod(myUsage.defaultPeriod)
        ? myUsage.defaultPeriod
        : PREFERENCE_DEFAULTS.myUsage.defaultPeriod,
    },
    modelGateway: {
      favouriteModels: Array.isArray(modelGateway.favouriteModels)
        ? modelGateway.favouriteModels.filter((x): x is string => typeof x === 'string')
        : PREFERENCE_DEFAULTS.modelGateway.favouriteModels,
    },
    skills: {
      favouriteSkills: Array.isArray(skills.favouriteSkills)
        ? skills.favouriteSkills.filter((x): x is string => typeof x === 'string' && x !== '')
        : PREFERENCE_DEFAULTS.skills.favouriteSkills,
    },
    setup: {
      stepsDismissed:
        (stored.setup as Partial<UserPreferences['setup']> | undefined)?.stepsDismissed === true,
    },
  };
}

/**
 * Reads the stored sidebar section. Documents from before the sidebar had plain groups also hold
 * what was open in it, which is left out and goes with the next save.
 */
function mergeSidebar(raw: unknown): SidebarPreferences {
  const stored = typeof raw === 'object' && raw !== null ? (raw as Record<string, unknown>) : {};
  return {
    collapsed: stored.collapsed === true,
    width: widthWithin(SIDEBAR_WIDTH, stored.width),
  };
}

/** A stored width within its limits: one from another release or another hand may be out of range. */
function widthWithin(limits: { min: number; max: number; default: number }, width: unknown) {
  return typeof width === 'number' && Number.isFinite(width)
    ? Math.round(Math.min(limits.max, Math.max(limits.min, width)))
    : limits.default;
}

function mergeRunPanes(raw: unknown): RunPanesPreferences {
  const stored = typeof raw === 'object' && raw !== null ? (raw as Record<string, unknown>) : {};
  return {
    runs: widthWithin(RUN_PANE_WIDTH.runs, stored.runs),
    details: widthWithin(RUN_PANE_WIDTH.details, stored.details),
  };
}

/** Reads the stored dashboard section, dropping what is not the right shape. */
function mergeDashboard(raw: unknown): DashboardPreferences {
  const stored = typeof raw === 'object' && raw !== null ? (raw as Record<string, unknown>) : {};
  const { period, preset, widgets, toldOf } = stored;
  const seen = new Set<string>();
  return {
    period: isDashboardPeriod(period) ? period : DASHBOARD_DEFAULTS.period,
    preset: preset === 'operations' ? 'operations' : DASHBOARD_DEFAULTS.preset,
    widgets: Array.isArray(widgets)
      ? widgets.flatMap((entry: unknown): PlacedWidget[] => {
          if (typeof entry !== 'object' || entry === null) return [];
          const { id, size } = entry as Record<string, unknown>;
          if (typeof id !== 'string' || id === '' || seen.has(id)) return [];
          seen.add(id);
          return [{ id, size: size === 'full' ? 'full' : 'half' }];
        })
      : null,
    toldOf: Number.isInteger(toldOf) ? (toldOf as number) : DASHBOARD_DEFAULTS.toldOf,
  };
}

/**
 * Serialise preferences sparsely: only include keys that differ from defaults.
 * The returned object is sent as the PUT body so orphaned keys cannot accumulate.
 */
export function serializeSparse(prefs: UserPreferences): Record<string, unknown> {
  const doc: Record<string, unknown> = {};

  const sidebar: Record<string, unknown> = {};
  if (prefs.sidebar.collapsed) sidebar.collapsed = true;
  if (prefs.sidebar.width !== SIDEBAR_DEFAULTS.width) sidebar.width = prefs.sidebar.width;
  if (Object.keys(sidebar).length > 0) doc.sidebar = sidebar;

  const runPanes: Record<string, unknown> = {};
  if (prefs.runPanes.runs !== RUN_PANES_DEFAULTS.runs) runPanes.runs = prefs.runPanes.runs;
  if (prefs.runPanes.details !== RUN_PANES_DEFAULTS.details)
    runPanes.details = prefs.runPanes.details;
  if (Object.keys(runPanes).length > 0) doc.runPanes = runPanes;

  const dashboard: Record<string, unknown> = {};
  if (prefs.dashboard.period !== DASHBOARD_DEFAULTS.period) {
    dashboard.period = prefs.dashboard.period;
  }
  if (prefs.dashboard.preset !== DASHBOARD_DEFAULTS.preset) {
    dashboard.preset = prefs.dashboard.preset;
  }
  if (prefs.dashboard.widgets !== null) dashboard.widgets = prefs.dashboard.widgets;
  if (prefs.dashboard.toldOf !== DASHBOARD_DEFAULTS.toldOf) {
    dashboard.toldOf = prefs.dashboard.toldOf;
  }
  if (Object.keys(dashboard).length > 0) doc.dashboard = dashboard;

  const tables: Record<string, unknown> = {};
  if (prefs.tables.defaultPageSize !== PREFERENCE_DEFAULTS.tables.defaultPageSize) {
    tables.defaultPageSize = prefs.tables.defaultPageSize;
  }
  const nonEmptyColumns = Object.fromEntries(
    Object.entries(prefs.tables.columns).filter(([, v]) => Object.keys(v).length > 0),
  );
  if (Object.keys(nonEmptyColumns).length > 0) {
    tables.columns = nonEmptyColumns;
  }
  if (Object.keys(tables).length > 0) doc.tables = tables;

  if (prefs.analytics.defaultPeriod !== PREFERENCE_DEFAULTS.analytics.defaultPeriod) {
    doc.analytics = { defaultPeriod: prefs.analytics.defaultPeriod };
  }

  if (prefs.myUsage.defaultPeriod !== PREFERENCE_DEFAULTS.myUsage.defaultPeriod) {
    doc.myUsage = { defaultPeriod: prefs.myUsage.defaultPeriod };
  }

  const mgKeys: Record<string, unknown> = {};
  if (prefs.modelGateway.favouriteModels.length > 0) {
    mgKeys.favouriteModels = prefs.modelGateway.favouriteModels;
  }
  if (Object.keys(mgKeys).length > 0) doc.modelGateway = mgKeys;

  if (prefs.skills.favouriteSkills.length > 0) {
    doc.skills = { favouriteSkills: prefs.skills.favouriteSkills };
  }

  if (prefs.setup.stepsDismissed) {
    doc.setup = { stepsDismissed: true };
  }

  return doc;
}

// ── Type guards ───────────────────────────────────────────────────────────────

const VALID_PERIODS = new Set<PeriodValue>(['7d', '30d', '90d']);
const VALID_DASHBOARD_PERIODS = new Set<unknown>(['24h', '7d', '30d', '90d']);
const VALID_PAGE_SIZES = new Set<PageSize>([10, 25, 50, 100]);

function isValidPeriod(v: unknown): v is PeriodValue {
  return typeof v === 'string' && VALID_PERIODS.has(v as PeriodValue);
}

function isDashboardPeriod(v: unknown): v is DashboardPeriod {
  return VALID_DASHBOARD_PERIODS.has(v);
}

function isValidPageSize(v: unknown): v is PageSize {
  return typeof v === 'number' && VALID_PAGE_SIZES.has(v as PageSize);
}
