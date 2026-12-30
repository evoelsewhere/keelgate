/**
 * routes.ts
 *
 * Single source of truth for every internal page route in the keelgate app.
 *
 * Add a new entry here when adding a new page. Removing an entry here
 * will produce a compile error at every `AppLink` call site that
 * references the deleted route — dead links cannot be silently introduced.
 *
 * Import the `AppRoute` type when you need to accept or store a route
 * value outside of an `AppLink` (e.g. in a `redirect()` call or a
 * nav config array).
 *
 * @example
 *   import { APP_ROUTES, type AppRoute } from '@keelgate/lib/routing';
 */

import { ApiRoute } from './api-routes';

// ── Page routes ───────────────────────────────────────────────────────────────

/** The Triggers page query keys that open one trigger's or one delivery's modal. */
export const TRIGGER_LINK = {
  trigger: 'trigger',
  /** Lists only the triggers on the source of this name. */
  source: 'source',
  tab: 'tab',
  deliveriesTab: 'deliveries',
  delivery: 'delivery',
} as const;

/** The profile page query keys that carry the result of an account link sign-in. */
export const PROFILE_LINK = {
  linked: 'linked',
  error: 'link_error',
} as const;

/** The Integrations page's tabs. The selected tab is in the `tab` query; none is Integrations. */
export const INTEGRATIONS_TABS = ['integrations', 'connections', 'mcp-servers'] as const;
export type IntegrationsTab = (typeof INTEGRATIONS_TABS)[number];
export const INTEGRATIONS_TAB_PARAM = 'tab';
/** The Connections tab query key that opens one connection's detail. */
export const CONNECTION_PARAM = 'connection';

/** A query as a page reads it, or as the browser holds it. */
type Query = URLSearchParams | Record<string, string | string[] | undefined>;

/** The Integrations page on one tab. Other params in `query` are kept. */
function integrationsTab(tab: IntegrationsTab, query: Query = {}): string {
  const params = new URLSearchParams();
  const entries = query instanceof URLSearchParams ? query.entries() : Object.entries(query);
  for (const [key, value] of entries) {
    for (const v of [value ?? []].flat()) params.append(key, v);
  }
  if (tab === 'integrations') params.delete(INTEGRATIONS_TAB_PARAM);
  else params.set(INTEGRATIONS_TAB_PARAM, tab);
  const search = params.toString();
  return search ? `/integrations?${search}` : '/integrations';
}

/** A run's own page. */
const runPath = (slug: string, runId: string) => `/agents/${slug}/runs/${runId}` as const;

export const APP_ROUTES = {
  home: '/',
  login: '/login',
  chat: '/chat',
  /** The chat page with one agent selected. */
  chatWith: (slug: string) => `/chat?agent=${encodeURIComponent(slug)}` as const,
  /**
   * OIDC authorization code callback — registered as the `redirect_uri` for
   * the browser-side OIDC client. Not navigated to directly; listed here so
   * it can be referenced in `PUBLIC_PATHS` without a bare string literal.
   */
  authCallback: '/auth/callback',

  // ── Control Plane ────────────────────────────────────────────────────────
  /** The page the console opens on; `home` redirects here. */
  dashboard: '/dashboard',
  /** Every run the viewer can read. */
  runs: '/runs',
  /** The issues and pull requests with runs, and where each is. */
  tickets: '/runs/tickets',
  agents: {
    list: '/agents' as const,
    /** Opens the agent builder modal over the agents list (?agent=new). */
    new: '/agents?agent=new' as const,
    detail: (slug: string) => `/agents/${slug}` as const,
    /**
     * `runsQuery` marks a run opened from the Runs page: its back link returns there with that
     * query, so the filters come back.
     */
    run: (slug: string, runId: string, runsQuery?: string) => {
      const path = runPath(slug, runId);
      if (runsQuery === undefined) return path;
      const query = new URLSearchParams({ from: 'runs' });
      if (runsQuery) query.set('runs', runsQuery);
      return `${path}?${query.toString()}` as const;
    },
    /** A run opened from the chat page: its left pane lists the viewer's own runs. */
    chatRun: (slug: string, runId: string) => `${runPath(slug, runId)}?from=chat` as const,
  },
  /** The repositories that bring agents, and how the work goes through each. */
  factories: {
    list: '/factories',
    detail: (id: string) => `/factories/${encodeURIComponent(id)}` as const,
  },
  /** What waits for a decision, and the memories of repositories. An agent's own are on its page. */
  memory: {
    list: '/memory',
    /** Opens one repository's memories. */
    repository: (name: string) => `/memory?repository=${encodeURIComponent(name)}` as const,
  },
  integrations: {
    list: '/integrations',
    tab: integrationsTab,
    /** The MCP server form filled in from a plugin's remote server. */
    addMcpServer: (source: string, plugin: string, server: string) =>
      integrationsTab('mcp-servers', { add: [source, plugin, server].join('/') }),
    detail: (name: string) => `/integrations/${encodeURIComponent(name)}` as const,
    /** GitHub returns here with `code` and `state` after it made the App. */
    githubCreated: '/integrations/github/created',
    /** GitHub returns here after the App of the setup was installed. */
    githubInstalled: (id: string) =>
      `/integrations/github/installed/${encodeURIComponent(id)}` as const,
  },
  environments: '/environments',
  sandboxImages: '/environments/images',
  teamServices: '/environments/services',
  triggers: '/triggers',
  /** The Triggers page listing only the triggers on one source, by its name. */
  triggersOnSource: (name: string) =>
    `/triggers?${TRIGGER_LINK.source}=${encodeURIComponent(name)}` as const,
  /** Opens the Triggers page on one trigger's modal. */
  trigger: (id: string) => `/triggers?${TRIGGER_LINK.trigger}=${encodeURIComponent(id)}` as const,
  /** Opens the Triggers page's Deliveries tab on one delivery's modal. */
  triggerDelivery: (id: string) =>
    `/triggers?${TRIGGER_LINK.tab}=${TRIGGER_LINK.deliveriesTab}&${TRIGGER_LINK.delivery}=${encodeURIComponent(id)}` as const,
  events: '/events',
  mcpGateway: {
    server: (slug: string) => `/mcp-gateway/${slug}` as const,
  },
  /** Skills and plugins. The address keeps the section's first name. */
  catalogs: {
    /** The library: every skill and plugin in one list. */
    root: '/catalogs',
    /** A skill is addressed by its folder path; each segment is encoded on its own. */
    skill: (slug: string, path: string) =>
      `/catalogs/skills/${encodeURIComponent(slug)}/${path.split('/').map(encodeURIComponent).join('/')}` as const,
    /** Opens the Add dialog with the repository address filled in. */
    add: (address: string) => `/catalogs?add=${encodeURIComponent(address)}` as const,
    plugin: (source: string, name: string) =>
      `/catalogs/plugins/${encodeURIComponent(source)}/${encodeURIComponent(name)}` as const,
    /** The section's Bundles page, which shares the library's address. */
    bundles: '/catalogs?tab=bundles',
    bundle: (slug: string) => `/catalogs/bundles/${encodeURIComponent(slug)}` as const,
    /** Where the library comes from. Its source filter leads here. */
    sources: '/catalogs/sources',
    source: (slug: string) => `/catalogs/sources/${encodeURIComponent(slug)}` as const,
    /** A preview before an import or an update. `query` says how to start it again. */
    draft: (id: string, query = '') =>
      `/catalogs/drafts/${encodeURIComponent(id)}${query ? `?${query}` : ''}` as const,
  },

  // ── Policy ───────────────────────────────────────────────────────────────
  policy: {
    overview: '/policy/overview',
    grants: '/policy/grants',
    roles: '/policy/roles',
    vocabulary: '/policy/vocabulary',
    routes: '/policy/routes',
    evaluate: '/policy/evaluate',
  },
  identity: '/identity',

  // ── Account ─────────────────────────────────────────────────────────────
  profile: '/profile',

  // ── System ───────────────────────────────────────────────────────────────
  storage: '/storage',
  settings: '/settings',
  /** The settings of the whole install, which only its managing tenant may see. */
  platformSettings: '/settings/platform',

  // ── Model Gateway ─────────────────────────────────────────────────────────
  modelGateway: {
    overview: '/model-gateway/overview',
    models: '/model-gateway/models',
    catalog: '/model-gateway/catalog',
    myUsage: '/model-gateway/my-usage',
    analytics: '/model-gateway/analytics',
    analyticsPrincipal: (id: string) =>
      `/model-gateway/analytics/principals/${encodeURIComponent(id)}` as const,
    budgets: '/model-gateway/budgets',
    logs: '/model-gateway/logs',
    keys: '/model-gateway/keys',
    setup: '/model-gateway/setup',
  },
} as const;

/**
 * Recursively extracts every leaf string value from a nested const object.
 * Used so that `AppRoute` covers both flat and grouped route entries.
 */
type LeafRoutes<T> = T extends string
  ? T
  : T extends Record<string, unknown>
    ? { [K in keyof T]: LeafRoutes<T[K]> }[keyof T]
    : never;

/**
 * Every valid internal page route in the keelgate app.
 *
 * This is a compile-time exhaustive union — passing a string that is not
 * in `APP_ROUTES` to an `AppLink` is a TypeScript error.
 */
export type AppRoute = LeafRoutes<typeof APP_ROUTES>;

// ── Public paths ──────────────────────────────────────────────────────────────

/**
 * Paths that do not require an authenticated session.
 *
 * Consumed by the Edge middleware (`proxy.ts`) to skip the session check.
 * Both page routes and BFF API routes are included so the middleware lets
 * the auth flow through end-to-end without interruption.
 */
export const PUBLIC_PATHS: ReadonlySet<string> = new Set([
  APP_ROUTES.login,
  // OIDC callback page — receives the code/state from the provider and
  // completes the browser-side token exchange before posting to the BFF.
  APP_ROUTES.authCallback,
  // BFF session endpoint — POST (seal session) and GET (read session) are
  // both public because they are called during and after the auth flow.
  ApiRoute.session.POST(),
  // Logout is always reachable so an expired session can still be cleared.
  ApiRoute.logout.POST(),
  // Health endpoint — must be reachable without a session for monitoring and
  // external load balancer health checks that come through the ingress.
  ApiRoute.health.GET(),
  // Home Realm Discovery — resolves OIDC tenant config from an email address.
  // Must be public because it is called before any session exists (pre-auth).
  // The middleware matches pathname only (no query string), so we register the
  // bare path here rather than a URL with ?email= baked in.
  ApiRoute.discover.PATH(),
  // Code exchange for Cloudflare Access sign-in, which runs before a session exists.
  ApiRoute.oidcToken.PATH(),
]);

/**
 * Paths that need a session but check it themselves.
 *
 * Not public: the person on them is signed in, so the access token has to be renewed there as
 * on any other path — else it runs out while an OAuth request waits. But the proxy's answer to a
 * request without a session is wrong on them: a redirect to sign-in carries a pathname-only
 * `next` and drops the query of the request that led here, and a 401 reaches the person as raw
 * JSON in the middle of a flow. So `proxy.ts` renews the token and passes the request on.
 */
export const SELF_CHECKED_SESSION_PATHS: ReadonlySet<string> = new Set([
  // MCP OAuth consent page: leads to sign-in itself, keeping the FULL authorize
  // URL — OAuth query included — in `next`.
  '/mcp/authorize',
  // The consent decision it posts: answers in JSON, and the client must hear
  // that it got no access.
  '/api/mcp/authorize',
  // Account link callback: leads to sign-in itself, keeping the code and state of
  // the link it is finishing.
  ApiRoute.integrationLinks.callback(),
]);

// ── Redirect safety ───────────────────────────────────────────────────────────

/**
 * Returns `true` when `path` is a safe relative redirect destination.
 * Rejects absolute URLs, protocol-relative URLs, and paths that start with
 * `//` to prevent open-redirect attacks.
 */
export function isSafeRedirectPath(path: string): boolean {
  if (!path || !path.startsWith('/')) return false;
  if (path.startsWith('//')) return false;
  try {
    // Reject anything that resolves to a different origin.
    const url = new URL(path, 'http://localhost');
    return url.origin === 'http://localhost';
  } catch {
    return false;
  }
}
