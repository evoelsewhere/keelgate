import type { IconName } from '@keelgate/hades';

import { APP_ROUTES, TRIGGER_LINK } from '@keelgate/lib/routing';

// ─── Types ────────────────────────────────────────────────────────────────────

/**
 * One page of a place. A place with several shows them in the top bar.
 */
export interface NavPage {
  /** Stable id, unique across every place and page. Never reuse one. */
  id: string;
  label: string;
  /** The page, with its query when it shares an address, such as `/catalogs?tab=bundles`. */
  href: string;
  /** The scope the page asks for, or several when it asks for each of them. */
  requiredScope?: string | string[];
  /** Show the page when the viewer holds a scope below `requiredScope`, as it lists per resource. */
  allowNarrowerScope?: boolean;
  /** Other scopes that open the page, each also when the viewer holds only one below it. */
  orWithin?: string | readonly string[];
  /** Path prefixes of pages that belong here and live elsewhere, such as a detail page. */
  alsoActiveOn?: string[];
  /** Reached from another page of the place: the search finds it, and the top bar leaves it out. */
  unlisted?: boolean;
}

/** An entry of the sidebar. It leads to the first of its pages that the viewer may open. */
export interface NavPlace {
  /** Stable id, with the same rules as a page's. */
  id: string;
  label: string;
  icon: IconName;
  /** What the place was called before, so that the search still finds it by that name. */
  formerly?: string;
  /** In the order the top bar shows them; the first is the place's own page. */
  pages: [NavPage, ...NavPage[]];
}

export interface NavGroup {
  id: string;
  /** The heading above the group; the first group has none. */
  label?: string;
  places: NavPlace[];
}

// ─── The navigation ───────────────────────────────────────────────────────────
//
// The sidebar holds places and nothing below them, so that it fits a laptop screen. A new page goes
// under the place it belongs to; a new place needs a reason to be one click away from everywhere.
// The order here is the order shown.

/** A place that is one page: the page takes the place's name. */
function single(
  id: string,
  label: string,
  icon: IconName,
  href: string,
  rest: Partial<NavPage> = {},
): NavPlace {
  return { id, label, icon, pages: [{ id: `${id}.page`, label, href, ...rest }] };
}

const HOME: NavPlace[] = [
  // Not at `/`: a place is active on every page beneath its path.
  single('dashboard', 'Dashboard', 'place-dashboard', APP_ROUTES.dashboard),
  {
    id: 'runs',
    label: 'Runs',
    icon: 'place-runs',
    pages: [
      { id: 'runs.page', label: 'Runs', href: APP_ROUTES.runs },
      { id: 'runs.tickets', label: 'Tickets', href: APP_ROUTES.tickets },
    ],
  },
];

const BUILD: NavPlace[] = [
  // A factory holds agents and the triggers that start them. The lists of all agents and all triggers stand beside it, for
  // those that no factory holds and for a viewer who may see single agents only.
  {
    id: 'factories',
    label: 'Factories',
    icon: 'place-factories',
    pages: [
      {
        id: 'factories.page',
        label: 'Factories',
        href: APP_ROUTES.factories.list,
        requiredScope: 'agents:types:read',
        orWithin: ['factories:read', 'factories:create'],
      },
      {
        id: 'factories.agents',
        label: 'All agents',
        href: APP_ROUTES.agents.list,
        requiredScope: 'agents:types:read',
        allowNarrowerScope: true,
      },
      {
        id: 'factories.triggers',
        label: 'All triggers',
        href: APP_ROUTES.triggers,
        requiredScope: 'triggers:read',
        allowNarrowerScope: true,
      },
      {
        id: 'factories.deliveries',
        label: 'Deliveries',
        href: `${APP_ROUTES.triggers}?${TRIGGER_LINK.tab}=${TRIGGER_LINK.deliveriesTab}`,
        requiredScope: 'triggers:read',
        allowNarrowerScope: true,
      },
      // The proposals that wait, and the memories of repositories. Whoever may read an agent sees the proposals for it, and
      // no repository.
      {
        id: 'factories.memory',
        label: 'Memory',
        href: APP_ROUTES.memory.list,
        requiredScope: 'agents:memories:read',
        orWithin: 'agents:types:read',
      },
    ],
  },
  {
    id: 'environments',
    label: 'Environments',
    icon: 'place-environments',
    pages: [
      {
        id: 'environments.list',
        label: 'Environments',
        href: APP_ROUTES.environments,
        requiredScope: 'agents:environments:read',
      },
      {
        id: 'environments.images',
        label: 'Sandbox images',
        href: APP_ROUTES.sandboxImages,
        requiredScope: 'agents:environments:read',
      },
      {
        id: 'environments.services',
        label: 'Your services',
        href: APP_ROUTES.teamServices,
        requiredScope: 'agents:environments:read',
      },
    ],
  },
  {
    id: 'skills',
    label: 'Skills & plugins',
    icon: 'place-catalogs',
    formerly: 'Catalogs',
    pages: [
      {
        id: 'skills.list',
        label: 'Library',
        href: APP_ROUTES.catalogs.root,
        requiredScope: 'skills:read',
      },
      {
        id: 'skills.bundles',
        label: 'Bundles',
        href: APP_ROUTES.catalogs.bundles,
        requiredScope: 'skills:read',
        alsoActiveOn: ['/catalogs/bundles/'],
      },
      // The library's source filter leads there.
      {
        id: 'skills.sources',
        label: 'Sources',
        href: APP_ROUTES.catalogs.sources,
        requiredScope: 'skills:read',
        unlisted: true,
      },
    ],
  },
  {
    id: 'integrations',
    label: 'Integrations',
    icon: 'place-integrations',
    pages: [
      {
        id: 'integrations.list',
        label: 'Integrations',
        href: APP_ROUTES.integrations.list,
        requiredScope: 'platform:integrations:read',
      },
      {
        id: 'integrations.connections',
        label: 'Connections',
        href: APP_ROUTES.integrations.tab('connections'),
        requiredScope: 'platform:connections:read',
      },
      // Every reader sees the MCP servers. A server's own page lives under /mcp-gateway.
      {
        id: 'integrations.mcp-servers',
        label: 'MCP servers',
        href: APP_ROUTES.integrations.tab('mcp-servers'),
        alsoActiveOn: [APP_ROUTES.mcpGateway.server('')],
      },
    ],
  },
];

const GATEWAY: NavPlace[] = [
  {
    id: 'model-gateway.models',
    label: 'Models',
    icon: 'place-models',
    pages: [
      {
        id: 'model-gateway.models.list',
        label: 'Models',
        href: APP_ROUTES.modelGateway.models,
        requiredScope: 'inference:list',
      },
      {
        id: 'model-gateway.catalog',
        label: 'Model catalog',
        href: APP_ROUTES.modelGateway.catalog,
        requiredScope: 'platform:catalog:read',
      },
    ],
  },
  {
    id: 'model-gateway.usage',
    label: 'Usage',
    icon: 'place-usage',
    pages: [
      {
        id: 'model-gateway.overview',
        label: 'Overview',
        href: APP_ROUTES.modelGateway.overview,
        requiredScope: 'platform:analytics:read',
      },
      // Everyone may see their own usage, and their own log.
      { id: 'model-gateway.my-usage', label: 'My usage', href: APP_ROUTES.modelGateway.myUsage },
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
    label: 'API keys',
    icon: 'place-api-keys',
    pages: [
      { id: 'model-gateway.keys.list', label: 'API keys', href: APP_ROUTES.modelGateway.keys },
      { id: 'model-gateway.setup', label: 'Setup', href: APP_ROUTES.modelGateway.setup },
    ],
  },
];

const GOVERN: NavPlace[] = [
  single('events', 'Events', 'place-events', APP_ROUTES.events, { requiredScope: 'events:read' }),
  {
    id: 'policy',
    label: 'Policy',
    icon: 'place-policy',
    pages: [
      {
        id: 'policy.overview',
        label: 'Overview',
        href: APP_ROUTES.policy.overview,
        requiredScope: 'platform:grants:read',
      },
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
      // It shares the overview's address, which only a reader of grants may open.
      {
        id: 'policy.applications',
        label: 'Applications',
        href: `${APP_ROUTES.policy.overview}?tab=applications`,
        requiredScope: ['platform:grants:read', 'platform:oauth-clients:read'],
      },
    ],
  },
  single('platform-settings', 'Settings', 'place-settings', APP_ROUTES.platformSettings, {
    requiredScope: 'platform:settings:read',
  }),
];

export const NAV_GROUPS: NavGroup[] = [
  { id: 'home', places: HOME },
  { id: 'build', label: 'Build', places: BUILD },
  { id: 'gateway', label: 'Gateway', places: GATEWAY },
  { id: 'govern', label: 'Govern', places: GOVERN },
];

/**
 * Every Model Gateway page. The section's index page sends the viewer to the first of these they
 * may open: the overview, for those who may read it.
 */
export const MODEL_GATEWAY_PAGES: NavPage[] = GATEWAY.flatMap((place) => place.pages).sort(
  (a, b) =>
    Number(b.href === APP_ROUTES.modelGateway.overview) -
    Number(a.href === APP_ROUTES.modelGateway.overview),
);
