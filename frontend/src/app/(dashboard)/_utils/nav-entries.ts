import type { IconName } from '@keelgate/hades';

import { APP_ROUTES, TRIGGER_LINK } from '@keelgate/lib/routing';

// ─── Types ────────────────────────────────────────────────────────────────────

/**
 * Which live figure an entry or a group shows as its badge. The sidebar reads the figures from
 * `NavBadgesProvider`; an entry with no figure, or a zero, shows no badge.
 */
export type NavBadgeKey = 'runs-running' | 'runs-attention' | 'agents-running';

type NavEntryBase = {
  /**
   * Stable id, unique across every group, item and child. A person's saved order and folded
   * groups are keyed by it, so changing one resets what was saved for it. Never reuse an id.
   */
  id: string;
  label: string;
  /** The page, with its query when the entry is one tab of a page, such as `/catalogs?tab=bundles`. */
  href: string;
  wip?: boolean;
  requiredScope?: string;
  /** Show the entry when the user holds a scope below `requiredScope`, as the page lists per resource. */
  allowNarrowerScope?: boolean;
  /** Extra path prefixes whose pages keep this entry active, such as a detail page that lives elsewhere. */
  alsoActiveOn?: string[];
  badgeKey?: NavBadgeKey;
};

/** A child of an item: a page of its own, shown under the item and moved only inside it. */
export type NavChild = NavEntryBase & { icon?: IconName };

export type NavEntry = NavEntryBase & {
  icon: IconName;
  children?: NavChild[];
};

export type NavGroup = {
  /** Stable id of the group, with the same rules as an entry's. */
  id: string;
  label: string;
  items: NavEntry[];
  /** The live figure the group shows beside its label. */
  badgeKey?: NavBadgeKey;
};

// ─── Nav arrays ───────────────────────────────────────────────────────────────
//
// The sidebar must fit a laptop screen without a scrollbar, so the top level holds what a person
// opens daily and related pages sit under one parent as child items. Every page is still one click
// from its parent. The order here is the order shown.

const CONTROL_PLANE_NAV: NavEntry[] = [
  // Not at `/`: an entry is active on every page beneath its path.
  {
    id: 'dashboard',
    label: 'Dashboard',
    href: APP_ROUTES.dashboard,
    icon: 'layout-dashboard',
  },
  {
    id: 'runs',
    label: 'Runs',
    href: APP_ROUTES.runs,
    icon: 'play-circle',
    badgeKey: 'runs-running',
  },
  {
    id: 'agents',
    label: 'Agents',
    href: APP_ROUTES.agents.list,
    icon: 'bot',
    requiredScope: 'agents:types:read',
    allowNarrowerScope: true,
    badgeKey: 'agents-running',
  },
  {
    id: 'triggers',
    label: 'Triggers',
    href: APP_ROUTES.triggers,
    icon: 'zap',
    requiredScope: 'triggers:read',
    children: [
      {
        id: 'triggers.deliveries',
        label: 'Deliveries',
        href: `${APP_ROUTES.triggers}?${TRIGGER_LINK.tab}=${TRIGGER_LINK.deliveriesTab}`,
        requiredScope: 'triggers:read',
      },
    ],
  },
  {
    id: 'events',
    label: 'Events',
    href: APP_ROUTES.events,
    icon: 'activity',
    requiredScope: 'events:read',
  },
  {
    id: 'skills',
    label: 'Catalogs',
    href: APP_ROUTES.catalogs.root,
    icon: 'box',
    requiredScope: 'skills:read',
    children: [
      {
        id: 'skills.plugins',
        label: 'Plugins',
        href: APP_ROUTES.catalogs.plugins,
        requiredScope: 'skills:read',
        alsoActiveOn: ['/catalogs/plugins/'],
      },
      {
        id: 'skills.bundles',
        label: 'Bundles',
        href: APP_ROUTES.catalogs.bundles,
        requiredScope: 'skills:read',
        alsoActiveOn: ['/catalogs/bundles/'],
      },
    ],
  },
  // Every reader sees the page's MCP servers tab, so the entry needs no scope. A server's own
  // page lives under /mcp-gateway and keeps its entry active.
  {
    id: 'integrations',
    label: 'Integrations',
    href: APP_ROUTES.integrations.list,
    icon: 'webhook',
    children: [
      {
        id: 'integrations.connections',
        label: 'Connections',
        href: APP_ROUTES.integrations.tab('connections'),
      },
      {
        id: 'integrations.mcp-servers',
        label: 'MCP servers',
        href: APP_ROUTES.integrations.tab('mcp-servers'),
        alsoActiveOn: [APP_ROUTES.mcpGateway.server('')],
      },
    ],
  },
];

const MODEL_GATEWAY_ENTRIES: NavEntry[] = [
  {
    id: 'model-gateway.overview',
    label: 'Overview',
    href: APP_ROUTES.modelGateway.overview,
    icon: 'bar-chart',
    requiredScope: 'platform:analytics:read',
  },
  {
    id: 'model-gateway.models',
    label: 'Models',
    href: APP_ROUTES.modelGateway.models,
    icon: 'sparkles',
    requiredScope: 'inference:list',
    children: [
      {
        id: 'model-gateway.catalog',
        label: 'Model catalog',
        href: APP_ROUTES.modelGateway.catalog,
        requiredScope: 'platform:catalog:read',
      },
    ],
  },
  // My Usage needs no scope, so Usage is open to everyone, and its other pages show to those who
  // may read them.
  {
    id: 'model-gateway.my-usage',
    label: 'Usage',
    href: APP_ROUTES.modelGateway.myUsage,
    icon: 'line-chart',
    children: [
      {
        id: 'model-gateway.analytics',
        label: 'Analytics',
        href: APP_ROUTES.modelGateway.analytics,
        requiredScope: 'platform:analytics:read',
      },
      {
        id: 'model-gateway.budgets',
        label: 'Budgets',
        href: APP_ROUTES.modelGateway.budgets,
        requiredScope: 'platform:budgets:read',
      },
      { id: 'model-gateway.logs', label: 'Logs', href: APP_ROUTES.modelGateway.logs },
    ],
  },
  {
    id: 'model-gateway.keys',
    label: 'API Keys',
    href: APP_ROUTES.modelGateway.keys,
    icon: 'key',
    children: [{ id: 'model-gateway.setup', label: 'Setup', href: APP_ROUTES.modelGateway.setup }],
  },
];

/**
 * Every Model Gateway page, parents and children, in nav order. The section's index page sends the
 * viewer to the first of these they may open.
 */
export const MODEL_GATEWAY_NAV: (NavEntry | NavChild)[] = MODEL_GATEWAY_ENTRIES.flatMap((entry) => [
  entry,
  ...(entry.children ?? []),
]);

// Admin and rarely used pages, folded under one group.
const PLATFORM_NAV: NavEntry[] = [
  {
    id: 'environments',
    label: 'Environments',
    href: APP_ROUTES.environments,
    icon: 'layers',
    requiredScope: 'agents:environments:read',
  },
  {
    id: 'policy',
    label: 'Policy',
    href: APP_ROUTES.policy.overview,
    icon: 'shield-check',
    requiredScope: 'platform:grants:read',
    children: [
      {
        id: 'policy.grants',
        label: 'Grants',
        href: APP_ROUTES.policy.grants,
        requiredScope: 'platform:grants:read',
      },
      {
        id: 'policy.roles',
        label: 'Roles',
        href: APP_ROUTES.policy.roles,
        requiredScope: 'platform:roles:read',
      },
      {
        id: 'policy.vocabulary',
        label: 'Vocabulary',
        href: APP_ROUTES.policy.vocabulary,
        requiredScope: 'platform:grants:read',
      },
      {
        id: 'policy.routes',
        label: 'Routes',
        href: APP_ROUTES.policy.routes,
        requiredScope: 'platform:grants:read',
      },
      {
        id: 'policy.evaluate',
        label: 'Evaluate',
        href: APP_ROUTES.policy.evaluate,
        requiredScope: 'platform:grants:read',
      },
    ],
  },
  {
    id: 'platform-settings',
    label: 'Settings',
    href: APP_ROUTES.platformSettings,
    icon: 'settings',
    requiredScope: 'platform:settings:read',
  },
];

// ─── Groups ───────────────────────────────────────────────────────────────────

export const NAV_GROUPS: NavGroup[] = [
  {
    id: 'control-plane',
    label: 'Control Plane',
    items: CONTROL_PLANE_NAV,
    badgeKey: 'runs-attention',
  },
  { id: 'model-gateway', label: 'Model Gateway', items: MODEL_GATEWAY_ENTRIES },
  { id: 'platform', label: 'Platform', items: PLATFORM_NAV },
];
