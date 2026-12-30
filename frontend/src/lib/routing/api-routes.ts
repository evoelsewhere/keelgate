/**
 * api-routes.ts
 *
 * Single source of truth for every BFF (Backend-for-Frontend) API route in
 * the keelgate app.
 *
 * Each entry is keyed by route name, then by HTTP method. Methods are
 * functions so that routes with optional query parameters can be built
 * type-safely at the call site rather than via string concatenation.
 *
 * Add a new entry here when adding a new BFF route handler under
 * `src/app/api/`. Removing an entry will produce a compile error at every
 * call site that references the deleted route.
 *
 * @example
 *   import { ApiRoute } from '@keelgate/lib/routing';
 *
 *   // Without parameter
 *   fetch(ApiRoute.logout.POST(), { method: 'POST' });
 *
 *   // With body
 *   fetch(ApiRoute.session.POST(), { method: 'POST', body: JSON.stringify({ id_token }) });
 */

import type { AgentInsightsPeriod, MemoryOwner } from '@keelgate/shared/api';

// ── Base segments ─────────────────────────────────────────────────────────────

const AUTH_BASE = '/api/auth' as const;
const API_BASE = '/api' as const;

// ── Route registry ────────────────────────────────────────────────────────────

/** The kinds of item the console adds, as their routes spell them. */
export type ConsoleItemKind = 'connections' | 'mcp-servers' | 'oauth-clients';

export const ApiRoute = {
  /**
   * `/api/health`
   *
   * Reachable without a session — used by monitoring and load-balancer health
   * checks that arrive through the ingress.
   */
  health: {
    GET: (): `${typeof API_BASE}/health` => `${API_BASE}/health`,
  },

  /**
   * `/api/identity/health`
   *
   * Proxies the identity service health check server-side so the browser never
   * communicates with the Go API directly. Displayed by the HealthStatus
   * component on the dashboard.
   */
  identityHealth: {
    GET: (): `${typeof API_BASE}/identity/health` => `${API_BASE}/identity/health`,
  },

  /**
   * `/api/identity/users`
   *
   * Returns all users in the caller's tenant. Does not require the
   * analytics scope — safe to call from admin pages.
   */
  identityUsers: {
    GET: (): `${typeof API_BASE}/identity/users` => `${API_BASE}/identity/users`,
  },

  /**
   * `/api/identity/user-names?ids=`
   *
   * The display names of people by id. Needs no directory scope.
   */
  identityUserNames: {
    GET: (ids: string[]): `${typeof API_BASE}/identity/user-names?${string}` =>
      `${API_BASE}/identity/user-names?${new URLSearchParams({ ids: ids.join(',') }).toString()}`,
  },

  /**
   * `/api/auth/logout`
   *
   * Revokes the keelgate tokens server-side (best-effort) and destroys the
   * iron-session cookie. The caller then opens `/login`.
   */
  logout: {
    POST: (): `${typeof AUTH_BASE}/logout` => `${AUTH_BASE}/logout`,
  },

  /**
   * `/api/auth/session`
   *
   * POST — called by the OIDC callback page with `{ id_token }` to exchange
   *        the provider id_token for a keelgate session cookie.
   *
   * GET  — returns the public (non-sensitive) portion of the current session
   *        for client components that need to know who is logged in.
   */
  session: {
    POST: (): `${typeof AUTH_BASE}/session` => `${AUTH_BASE}/session`,
    GET: (): `${typeof AUTH_BASE}/session` => `${AUTH_BASE}/session`,
  },

  /**
   * `/api/auth/discover?email=user@example.com`
   *
   * GET — Home Realm Discovery. Resolves the OIDC tenant config
   *       for a given email address by matching the email domain against
   *       registered tenant email domains.
   *
   * Returns `{ tenant_id, issuer_url, client_id, scopes }` — never the client secret.
   */
  discover: {
    /**
     * The bare path without query parameters — use this in `PUBLIC_PATHS`
     * because the middleware matches `pathname` (no query string) against the
     * set. `GET(email)` cannot be used there since it always includes `?email=`.
     */
    PATH: (): `${typeof AUTH_BASE}/discover` => `${AUTH_BASE}/discover`,
    GET: (email: string): `${typeof AUTH_BASE}/discover?email=${string}` =>
      `${AUTH_BASE}/discover?email=${encodeURIComponent(email)}`,
  },

  /**
   * `/api/auth/oidc-token?issuer=<issuer URL>`
   *
   * POST — makes the PKCE code exchange for Cloudflare Access issuers, whose token
   *        endpoint sends no CORS headers. `PATH()` is the bare path for `PUBLIC_PATHS`.
   */
  oidcToken: {
    PATH: (): `${typeof AUTH_BASE}/oidc-token` => `${AUTH_BASE}/oidc-token`,
    POST: (issuer: string): `${typeof AUTH_BASE}/oidc-token?issuer=${string}` =>
      `${AUTH_BASE}/oidc-token?issuer=${encodeURIComponent(issuer)}`,
  },

  /**
   * `/api/models`
   *
   * GET — proxies to the Go inference gateway `GET /v1/models` and returns
   *       the models the caller can use. Requires an authenticated session.
   */
  models: {
    GET: (): `${typeof API_BASE}/models` => `${API_BASE}/models`,
  },

  /**
   * `/api/policy/stats`
   *
   * GET — proxies to the policy-service `GET /api/v1/policy/stats`.
   */
  policyStats: {
    GET: (): `${typeof API_BASE}/policy/stats` => `${API_BASE}/policy/stats`,
  },

  /**
   * `/api/policy/grants`
   *
   * GET  — list grants for the caller's tenant.
   * POST — create a new grant.
   */
  policyGrants: {
    GET: (): `${typeof API_BASE}/policy/grants` => `${API_BASE}/policy/grants`,
    POST: (): `${typeof API_BASE}/policy/grants` => `${API_BASE}/policy/grants`,
  },

  /**
   * `/api/policy/grants/[id]`
   *
   * DELETE — revoke a grant by ID.
   */
  policyGrant: {
    DELETE: (id: string): `${typeof API_BASE}/policy/grants/${string}` =>
      `${API_BASE}/policy/grants/${id}`,
  },

  /**
   * `/api/policy/roles`
   *
   * GET — list role→scope mappings for the caller's tenant.
   * PUT — create or replace a role→scope mapping.
   */
  policyRoles: {
    GET: (): `${typeof API_BASE}/policy/roles` => `${API_BASE}/policy/roles`,
    PUT: (): `${typeof API_BASE}/policy/roles` => `${API_BASE}/policy/roles`,
  },

  /**
   * `/api/policy/roles/[role]`
   *
   * DELETE — remove a role→scope mapping.
   */
  policyRole: {
    DELETE: (role: string): `${typeof API_BASE}/policy/roles/${string}` =>
      `${API_BASE}/policy/roles/${encodeURIComponent(role)}`,
  },

  /**
   * `/api/policy/vocabulary`
   *
   * GET — list scope vocabulary with optional usage counts.
   */
  policyVocabulary: {
    GET: (): `${typeof API_BASE}/policy/vocabulary` => `${API_BASE}/policy/vocabulary`,
  },

  /**
   * `/api/policy/routes`
   *
   * GET — list all registered route→scope mappings.
   */
  policyRoutes: {
    GET: (): `${typeof API_BASE}/policy/routes` => `${API_BASE}/policy/routes`,
  },

  /**
   * `/api/policy/evaluate/explain`
   *
   * GET — scope explain for a principal (proxies to policy-service).
   */
  policyExplain: {
    GET: (): `${typeof API_BASE}/policy/evaluate/explain` => `${API_BASE}/policy/evaluate/explain`,
  },

  /**
   * `/api/policy/evaluate/simulate`
   *
   * POST — simulate a policy check (proxies to policy-service).
   */
  policySimulate: {
    POST: (): `${typeof API_BASE}/policy/evaluate/simulate` =>
      `${API_BASE}/policy/evaluate/simulate`,
  },

  /**
   * `/api/usage`
   *
   * GET — proxies to the Go inference gateway `GET /v1/usage` and returns
   *       inference usage records: the tenant's for a caller who may read its
   *       analytics, the caller's own otherwise. `scope` in the answer says which.
   *       Accepts an optional `key` query param to filter by a specific API key
   *       (PAT UUID), an optional `agent` (slug), an optional `status` (results,
   *       comma-separated, `failed` for all but success) and an optional `cursor`
   *       for cursor-based pagination.
   */
  usage: {
    GET: (params?: { key?: string; agent?: string; status?: string; cursor?: string }): string => {
      const qs = new URLSearchParams();
      if (params?.key) qs.set('key', params.key);
      if (params?.agent) qs.set('agent', params.agent);
      if (params?.status) qs.set('status', params.status);
      if (params?.cursor) qs.set('cursor', params.cursor);
      const q = qs.toString();
      return q ? `${API_BASE}/usage?${q}` : `${API_BASE}/usage`;
    },
  },

  /**
   * `/api/usage/stats`
   *
   * GET — how many requests the caller's key `token` (its id) has made.
   */
  usageStats: {
    GET: (token: string): `${typeof API_BASE}/usage/stats?token=${string}` =>
      `${API_BASE}/usage/stats?token=${encodeURIComponent(token)}`,
  },

  /**
   * `/api/analytics/me`
   *
   * GET — proxies to the Go inference gateway `GET /v1/analytics/me` and returns
   *       personal aggregated analytics for the authenticated principal.
   *       Accepts optional `days` (7 | 30 | 90), `granularity`, and `token_id` params.
   */
  analyticsMe: {
    GET: (params?: { days?: number; granularity?: string; tokenId?: string }): string => {
      const qs = new URLSearchParams();
      if (params?.days !== undefined) qs.set('days', String(params.days));
      if (params?.granularity) qs.set('granularity', params.granularity);
      if (params?.tokenId) qs.set('token_id', params.tokenId);
      const q = qs.toString();
      return q ? `${API_BASE}/analytics/me?${q}` : `${API_BASE}/analytics/me`;
    },
  },

  /**
   * `/api/analytics`
   *
   * GET — proxies to the Go inference gateway `GET /v1/analytics` and returns
   *       tenant-wide aggregated analytics. Requires `platform:analytics:read` scope.
   *       Accepts optional `days` (7 | 30 | 90), `granularity`, and `model_id` params.
   */
  analytics: {
    GET: (params?: { days?: number; granularity?: string; modelId?: string }): string => {
      const qs = new URLSearchParams();
      if (params?.days !== undefined) qs.set('days', String(params.days));
      if (params?.granularity) qs.set('granularity', params.granularity);
      if (params?.modelId) qs.set('model_id', params.modelId);
      const q = qs.toString();
      return q ? `${API_BASE}/analytics?${q}` : `${API_BASE}/analytics`;
    },
  },
  /** GET: how the organization's model calls went. Requires `platform:analytics:read`. */
  modelHealth: {
    window: (
      period: AgentInsightsPeriod,
    ): `${typeof API_BASE}/analytics/model-health?period=${AgentInsightsPeriod}` =>
      `${API_BASE}/analytics/model-health?period=${period}`,
  },

  /** GET: the memory agents may hold on the host and what holds it. Requires `agents:environments:read`. */
  runtimeCapacity: `${API_BASE}/runtime-capacity`,

  /** GET: how the platform's own services answer. For readers of the platform settings. */
  platformHealth: `${API_BASE}/platform-health`,

  /**
   * `/api/analytics/principals`
   *
   * GET — returns per-principal usage aggregates enriched with identity data.
   *       BFF orchestrates inference gateway + identity service.
   *       Requires `platform:analytics:read` scope.
   *       Accepts optional `days` (7 | 30 | 90), `page`, `limit`, `sort_by`,
   *       and `order` params.
   */
  analyticsPrincipals: {
    GET: (params?: {
      days?: number;
      page?: number;
      limit?: number;
      sort_by?: string;
      order?: string;
    }): string => {
      const qs = new URLSearchParams();
      if (params?.days !== undefined) qs.set('days', String(params.days));
      if (params?.page !== undefined) qs.set('page', String(params.page));
      if (params?.limit !== undefined) qs.set('limit', String(params.limit));
      if (params?.sort_by !== undefined) qs.set('sort_by', params.sort_by);
      if (params?.order !== undefined) qs.set('order', params.order);
      const q = qs.toString();
      return q ? `${API_BASE}/analytics/principals?${q}` : `${API_BASE}/analytics/principals`;
    },
  },

  /**
   * `/api/analytics/started-by`
   *
   * GET — the usage of runs an integration's trigger started, per person its sender was matched
   *       to, over `days` (7 | 30 | 90). Requires `platform:analytics:read`.
   */
  analyticsStartedBy: {
    GET: (days: number): `${typeof API_BASE}/analytics/started-by?days=${number}` =>
      `${API_BASE}/analytics/started-by?days=${days}`,
  },

  /**
   * `/api/analytics/principals/{id}`
   *
   * GET — proxies to the Go inference gateway `GET /v1/analytics/principals/{id}`
   *       and returns the full usage breakdown (time-series, KPIs, cost-by-model —
   *       same shape as `/api/analytics/me`) for the specified principal. Backs the
   *       admin drill-down from a Principals table row. Requires `platform:analytics:read`
   *       scope. Accepts optional `days` (7 | 30 | 90) and `granularity` params.
   */
  analyticsPrincipalById: {
    GET: (id: string, params?: { days?: number; granularity?: string }): string => {
      const qs = new URLSearchParams();
      if (params?.days !== undefined) qs.set('days', String(params.days));
      if (params?.granularity) qs.set('granularity', params.granularity);
      const q = qs.toString();
      const path = `${API_BASE}/analytics/principals/${encodeURIComponent(id)}`;
      return q ? `${path}?${q}` : path;
    },
  },

  /**
   * `/api/agents/insights?period=24h|7d|30d|90d`
   *
   * GET: the Agents page rollups. Usage, model split, spend over time, budgets
   * and run outcomes for one window.
   */
  agentInsights: {
    window: (
      period: AgentInsightsPeriod,
    ): `${typeof API_BASE}/agents/insights?period=${AgentInsightsPeriod}` =>
      `${API_BASE}/agents/insights?period=${period}`,
  },

  agentTypes: {
    list: (): `${typeof API_BASE}/agents/types` => `${API_BASE}/agents/types`,
    create: (): `${typeof API_BASE}/agents/types` => `${API_BASE}/agents/types`,
    detail: (id: string): `${typeof API_BASE}/agents/types/${string}` =>
      `${API_BASE}/agents/types/${id}`,
    delete: (id: string): `${typeof API_BASE}/agents/types/${string}` =>
      `${API_BASE}/agents/types/${id}`,
    /** GET: what a message to the agent can tag. `?q=&kind=&run=` */
    mentionables: (id: string): `${typeof API_BASE}/agents/types/${string}/mentionables` =>
      `${API_BASE}/agents/types/${id}/mentionables`,
    connectors: (): `${typeof API_BASE}/agents/connectors` => `${API_BASE}/agents/connectors`,
    mcpTools: (): `${typeof API_BASE}/agents/mcp-tools` => `${API_BASE}/agents/mcp-tools`,
    effectiveAccess: (id: string): `${typeof API_BASE}/agents/types/${string}/effective-access` =>
      `${API_BASE}/agents/types/${id}/effective-access`,
    /**
     * `/api/agents/types/effective-access`
     *
     * POST — resolves the effective-access view for a *draft* (unsaved)
     * connectivity config. Backs the Connectivity tab's live preview.
     */
    previewEffectiveAccess: (): `${typeof API_BASE}/agents/types/effective-access` =>
      `${API_BASE}/agents/types/effective-access`,
    /**
     * `/api/agents/types/overview/[slug]`
     *
     * GET: one agent's usage, spend, budget and run stats for one window. Powers
     *      the agent Overview.
     */
    overview: (
      slug: string,
      period: AgentInsightsPeriod,
    ): `${typeof API_BASE}/agents/types/overview/${string}?period=${AgentInsightsPeriod}` =>
      `${API_BASE}/agents/types/overview/${encodeURIComponent(slug)}?period=${period}`,
    /** GET: the agent's Graders with their standing over their window of graded runs. */
    graders: (id: string): `${typeof API_BASE}/agents/types/${string}/graders` =>
      `${API_BASE}/agents/types/${id}/graders`,
    /** GET: one Grader's standing, spec and its questions' failed and uncertain runs. */
    grader: (
      id: string,
      name: string,
    ): `${typeof API_BASE}/agents/types/${string}/graders/${string}` =>
      `${API_BASE}/agents/types/${id}/graders/${encodeURIComponent(name)}`,
    /** GET: the models a Grader of the agent can ask. */
    graderModels: (id: string): `${typeof API_BASE}/agents/types/${string}/grader-models` =>
      `${API_BASE}/agents/types/${id}/grader-models`,
    /** GET: the versions the agent's runs had, the one used last first. */
    configurations: (id: string): `${typeof API_BASE}/agents/types/${string}/configurations` =>
      `${API_BASE}/agents/types/${encodeURIComponent(id)}/configurations`,
    /** POST: gives the agent the instructions, model, effort and harness of one of its versions. */
    restoreConfiguration: (
      id: string,
      digest: string,
    ): `${typeof API_BASE}/agents/types/${string}/configurations/${string}/restore` =>
      `${API_BASE}/agents/types/${encodeURIComponent(id)}/configurations/${encodeURIComponent(digest)}/restore`,
    /** GET: the agent's cases, its latest comparisons and its gate. */
    evals: (id: string): `${typeof API_BASE}/agents/types/${string}/evals` =>
      `${API_BASE}/agents/types/${encodeURIComponent(id)}/evals`,
    /** PUT: what happens to a new version that no comparison tried. */
    evalGate: (id: string): `${typeof API_BASE}/agents/types/${string}/evals/gate` =>
      `${API_BASE}/agents/types/${encodeURIComponent(id)}/evals/gate`,
    /** POST: adds a case. */
    evalCases: (id: string): `${typeof API_BASE}/agents/types/${string}/evals/cases` =>
      `${API_BASE}/agents/types/${encodeURIComponent(id)}/evals/cases`,
    /** POST: begins a comparison. */
    evalTrials: (id: string): `${typeof API_BASE}/agents/types/${string}/evals/trials` =>
      `${API_BASE}/agents/types/${encodeURIComponent(id)}/evals/trials`,
    /**
     * `/api/agents/types/drafts`
     *
     * Agent type drafts — the builder's persistence. A draft is a saved form,
     * private to the caller; it holds no grant and provisions nothing.
     */
    drafts: (): `${typeof API_BASE}/agents/types/drafts` => `${API_BASE}/agents/types/drafts`,
    draft: (id: string): `${typeof API_BASE}/agents/types/drafts/${string}` =>
      `${API_BASE}/agents/types/drafts/${id}`,
  },

  /**
   * `/api/agents/environments`
   *
   * list/create — the tenant's environments (egress-host + connector bundles).
   * detail/delete — full-replace (PUT) or delete a single environment by ID.
   */
  environments: {
    list: (): `${typeof API_BASE}/agents/environments` => `${API_BASE}/agents/environments`,
    create: (): `${typeof API_BASE}/agents/environments` => `${API_BASE}/agents/environments`,
    detail: (id: string): `${typeof API_BASE}/agents/environments/${string}` =>
      `${API_BASE}/agents/environments/${id}`,
    delete: (id: string): `${typeof API_BASE}/agents/environments/${string}` =>
      `${API_BASE}/agents/environments/${id}`,
    /** GET lists what the setup script did and DELETE clears what it kept. */
    setup: (id: string): `${typeof API_BASE}/agents/environments/${string}/setup` =>
      `${API_BASE}/agents/environments/${encodeURIComponent(id)}/setup`,
  },

  sandboxServices: {
    list: (): `${typeof API_BASE}/agents/sandbox-services` => `${API_BASE}/agents/sandbox-services`,
    check: (): `${typeof API_BASE}/agents/sandbox-service-check` =>
      `${API_BASE}/agents/sandbox-service-check`,
    detail: (name: string): `${typeof API_BASE}/agents/sandbox-services/${string}` =>
      `${API_BASE}/agents/sandbox-services/${encodeURIComponent(name)}`,
    recheck: (name: string): `${typeof API_BASE}/agents/sandbox-services/${string}/check` =>
      `${API_BASE}/agents/sandbox-services/${encodeURIComponent(name)}/check`,
  },

  factories: {
    list: (): `${typeof API_BASE}/agents/factories` => `${API_BASE}/agents/factories`,
    detail: (id: string): `${typeof API_BASE}/agents/factories/${string}` =>
      `${API_BASE}/agents/factories/${encodeURIComponent(id)}`,
    activity: (id: string): `${typeof API_BASE}/agents/factories/${string}/activity` =>
      `${API_BASE}/agents/factories/${encodeURIComponent(id)}/activity`,
    limit: (id: string): `${typeof API_BASE}/agents/factories/${string}/limit` =>
      `${API_BASE}/agents/factories/${encodeURIComponent(id)}/limit`,
    export: (id: string): `${typeof API_BASE}/agents/factories/${string}/export` =>
      `${API_BASE}/agents/factories/${encodeURIComponent(id)}/export`,
    archive: (id: string): `${typeof API_BASE}/agents/factories/${string}/export/archive` =>
      `${API_BASE}/agents/factories/${encodeURIComponent(id)}/export/archive`,
    proposals: (id: string): `${typeof API_BASE}/agents/factories/${string}/proposals` =>
      `${API_BASE}/agents/factories/${encodeURIComponent(id)}/proposals`,
    people: (id: string): `${typeof API_BASE}/policy/factories/${string}/people` =>
      `${API_BASE}/policy/factories/${encodeURIComponent(id)}/people`,
    person: (
      id: string,
      principalId: string,
    ): `${typeof API_BASE}/policy/factories/${string}/people/${string}` =>
      `${API_BASE}/policy/factories/${encodeURIComponent(id)}/people/${encodeURIComponent(principalId)}`,
  },

  repositoryImports: {
    list: (): `${typeof API_BASE}/agents/repository-imports` =>
      `${API_BASE}/agents/repository-imports`,
    preview: (): `${typeof API_BASE}/agents/repository-import-preview` =>
      `${API_BASE}/agents/repository-import-preview`,
    branches: (
      connection: string,
      repository: string,
    ): `${typeof API_BASE}/agents/repository-import-branches?${string}` =>
      `${API_BASE}/agents/repository-import-branches?${new URLSearchParams({ connection, repository })}`,
    detail: (id: string): `${typeof API_BASE}/agents/repository-imports/${string}` =>
      `${API_BASE}/agents/repository-imports/${encodeURIComponent(id)}`,
    apply: (id: string): `${typeof API_BASE}/agents/repository-imports/${string}/apply` =>
      `${API_BASE}/agents/repository-imports/${encodeURIComponent(id)}/apply`,
  },

  environmentSuggestions: {
    suggest: (): `${typeof API_BASE}/agents/environment-suggestions` =>
      `${API_BASE}/agents/environment-suggestions`,
    repositories: (
      connection: string,
    ): `${typeof API_BASE}/agents/environment-suggestions?${string}` =>
      `${API_BASE}/agents/environment-suggestions?${new URLSearchParams({ connection })}`,
  },

  /** GET: the default and largest environment size, the presets and what the server has. */
  environmentSizes: {
    get: (): `${typeof API_BASE}/environment-sizes` => `${API_BASE}/environment-sizes`,
  },

  /** GET: the software catalogue and its templates. */
  environmentSoftware: {
    get: (): `${typeof API_BASE}/environment-software` => `${API_BASE}/environment-software`,
  },

  sandboxImages: {
    list: (): `${typeof API_BASE}/agents/sandbox-images` => `${API_BASE}/agents/sandbox-images`,
    check: (): `${typeof API_BASE}/agents/sandbox-image-check` =>
      `${API_BASE}/agents/sandbox-image-check`,
    detail: (name: string): `${typeof API_BASE}/agents/sandbox-images/${string}` =>
      `${API_BASE}/agents/sandbox-images/${encodeURIComponent(name)}`,
    recheck: (name: string): `${typeof API_BASE}/agents/sandbox-images/${string}/check` =>
      `${API_BASE}/agents/sandbox-images/${encodeURIComponent(name)}/check`,
  },

  /**
   * Triggers feature — webhook sources, triggers, and delivery log. Served by the
   * identity binary via the BFF.
   */
  triggerSources: {
    list: (): `${typeof API_BASE}/trigger-sources` => `${API_BASE}/trigger-sources`,
    create: (): `${typeof API_BASE}/trigger-sources` => `${API_BASE}/trigger-sources`,
    detail: (id: string): `${typeof API_BASE}/trigger-sources/${string}` =>
      `${API_BASE}/trigger-sources/${id}`,
    delete: (id: string): `${typeof API_BASE}/trigger-sources/${string}` =>
      `${API_BASE}/trigger-sources/${id}`,
    eventTypes: (id: string): `${typeof API_BASE}/trigger-sources/${string}/event-types` =>
      `${API_BASE}/trigger-sources/${id}/event-types`,
  },

  /** Per-provider schema catalogue: event types, category, fields and sender roles. */
  triggerProviders: {
    /** How to connect the tools that have a template. */
    templates: (): `${typeof API_BASE}/trigger-providers/templates` =>
      `${API_BASE}/trigger-providers/templates`,
    eventTypes: (provider: string): `${typeof API_BASE}/trigger-providers/${string}/event-types` =>
      `${API_BASE}/trigger-providers/${encodeURIComponent(provider)}/event-types`,
    fields: (
      provider: string,
      eventType: string,
    ): `${typeof API_BASE}/trigger-providers/${string}/fields?event_type=${string}` =>
      `${API_BASE}/trigger-providers/${encodeURIComponent(provider)}/fields?event_type=${encodeURIComponent(eventType)}`,
  },
  /** A platform event type's fields, from its schema on keelgate-events. */
  eventTypes: {
    fields: (eventType: string): `${typeof API_BASE}/event-types/${string}/fields` =>
      `${API_BASE}/event-types/${encodeURIComponent(eventType)}/fields`,
  },
  triggers: {
    /** Triggers with their stats over `window`, optionally one agent's. */
    list: (opts: { agentTypeId?: string; window?: string } = {}): string => {
      const qs = new URLSearchParams();
      if (opts.agentTypeId) qs.set('agent_type_id', opts.agentTypeId);
      if (opts.window !== undefined) qs.set('window', opts.window);
      const q = qs.toString();
      return q === '' ? `${API_BASE}/triggers` : `${API_BASE}/triggers?${q}`;
    },
    create: (): `${typeof API_BASE}/triggers` => `${API_BASE}/triggers`,
    detail: (id: string): `${typeof API_BASE}/triggers/${string}` => `${API_BASE}/triggers/${id}`,
    delete: (id: string): `${typeof API_BASE}/triggers/${string}` => `${API_BASE}/triggers/${id}`,
    fire: (id: string): `${typeof API_BASE}/triggers/${string}/fire` =>
      `${API_BASE}/triggers/${id}/fire`,
    /** Agent types a routed trigger may name, each marked runnable for the caller. */
    routingCandidates: (): `${typeof API_BASE}/triggers/routing/candidates` =>
      `${API_BASE}/triggers/routing/candidates`,
    /** What a router would choose for a delivery or a text. Starts nothing. */
    routingPreview: (): `${typeof API_BASE}/triggers/routing/preview` =>
      `${API_BASE}/triggers/routing/preview`,
    /** The platform event types an event trigger can listen for. */
    eventTypes: (): `${typeof API_BASE}/triggers/event-types` => `${API_BASE}/triggers/event-types`,
    /** Next fires for a cron expression, resolved by the scheduler itself. */
    schedulePreview: (): `${typeof API_BASE}/triggers/schedule-preview` =>
      `${API_BASE}/triggers/schedule-preview`,
  },

  /** How long delivery payloads are kept (GET and PUT). */
  triggerRetention: (): `${typeof API_BASE}/trigger-retention` => `${API_BASE}/trigger-retention`,

  triggerDeliveries: {
    /**
     * A page of deliveries, newest first. `sourceId` matches what arrived on
     * a source, and does not combine with the next two. `triggerId` matches every delivery that reached the
     * trigger, or one of several, and `status` its own outcome there; `agentTypeId` every delivery that reached one
     * of the agent's triggers. `senderUser` is `me` or a person's id, and keeps the deliveries
     * whose sender was matched to that person. `receivedAfter` bounds every page to the same
     * range. `cursor` is the previous page's `next_cursor`.
     */
    page: (opts: {
      sourceId?: string;
      triggerId?: string | readonly string[];
      agentTypeId?: string;
      status?: string;
      senderUser?: string;
      receivedAfter?: string;
      limit: number;
      cursor?: string;
    }): string => {
      const qs = new URLSearchParams({ limit: String(opts.limit) });
      if (opts.sourceId !== undefined) qs.set('source_id', opts.sourceId);
      for (const id of [opts.triggerId ?? []].flat()) qs.append('trigger_id', id);
      if (opts.agentTypeId !== undefined) qs.set('agent_type_id', opts.agentTypeId);
      if (opts.status !== undefined) qs.set('status', opts.status);
      if (opts.senderUser !== undefined) qs.set('sender_user', opts.senderUser);
      if (opts.receivedAfter !== undefined) qs.set('received_after', opts.receivedAfter);
      if (opts.cursor !== undefined) qs.set('cursor', opts.cursor);
      return `${API_BASE}/trigger-deliveries?${qs.toString()}`;
    },
    /** One delivery by id, whatever its age. */
    get: (id: string): `${typeof API_BASE}/trigger-deliveries/${string}` =>
      `${API_BASE}/trigger-deliveries/${encodeURIComponent(id)}`,
    /** Replay a delivery. Answers with the NEW delivery's id. */
    redeliver: (id: string): `${typeof API_BASE}/trigger-deliveries/${string}/redeliver` =>
      `${API_BASE}/trigger-deliveries/${id}/redeliver`,
  },

  runs: {
    list: (): `${typeof API_BASE}/agents/runs` => `${API_BASE}/agents/runs`,
    /** The live run list: SSE with the list's filters, `after` resuming past a seq. */
    stream: (params: URLSearchParams): `${typeof API_BASE}/agents/runs/stream?${string}` =>
      `${API_BASE}/agents/runs/stream?${params.toString()}`,
    skillUsage: (params: URLSearchParams): `${typeof API_BASE}/agents/runs/skill-usage?${string}` =>
      `${API_BASE}/agents/runs/skill-usage?${params.toString()}`,
    /** What queued runs wait for: those named, or every one the caller may read. */
    queue: (runIds: readonly string[]): `${typeof API_BASE}/agents/runs/queue${string}` => {
      const query = new URLSearchParams(runIds.map((id) => ['run_id', id])).toString();
      return `${API_BASE}/agents/runs/queue${query ? `?${query}` : ''}`;
    },
    /** A page of tickets. No cursor is the first page. */
    tickets: (
      cursor: string | null,
      limit: number,
    ): `${typeof API_BASE}/agents/runs/tickets?${string}` => {
      const query = new URLSearchParams({ limit: String(limit) });
      if (cursor) query.set('cursor', cursor);
      return `${API_BASE}/agents/runs/tickets?${query.toString()}`;
    },
    /** Where the time of a ticket went. */
    ticketTime: (ticketId: string): `${typeof API_BASE}/agents/runs/tickets/${string}/time` =>
      `${API_BASE}/agents/runs/tickets/${encodeURIComponent(ticketId)}/time`,
    /** Run stats across every agent the caller may read, for one window. */
    stats: (
      period: AgentInsightsPeriod,
    ): `${typeof API_BASE}/agents/runs/stats?period=${AgentInsightsPeriod}` =>
      `${API_BASE}/agents/runs/stats?period=${period}`,
    /** How the runs the caller may read ended, by bucket and by agent. */
    activity: (
      period: AgentInsightsPeriod,
    ): `${typeof API_BASE}/agents/runs/activity?period=${AgentInsightsPeriod}` =>
      `${API_BASE}/agents/runs/activity?period=${period}`,
    /** Why the runs the caller may read failed. */
    failures: (
      period: AgentInsightsPeriod,
    ): `${typeof API_BASE}/agents/runs/failures?period=${AgentInsightsPeriod}` =>
      `${API_BASE}/agents/runs/failures?period=${period}`,
    listForType: (typeId: string): `${typeof API_BASE}/agents/types/${string}/runs` =>
      `${API_BASE}/agents/types/${typeId}/runs`,
    start: (typeId: string): `${typeof API_BASE}/agents/types/${string}/runs` =>
      `${API_BASE}/agents/types/${typeId}/runs`,
    detail: (runId: string): `${typeof API_BASE}/agents/runs/${string}` =>
      `${API_BASE}/agents/runs/${runId}`,
    terminate: (runId: string): `${typeof API_BASE}/agents/runs/${string}` =>
      `${API_BASE}/agents/runs/${runId}`,
    /** POST: moves a queued run to the front of the organization's queue. */
    front: (runId: string): `${typeof API_BASE}/agents/runs/${string}/front` =>
      `${API_BASE}/agents/runs/${encodeURIComponent(runId)}/front`,
    messages: (runId: string): `${typeof API_BASE}/agents/runs/${string}/messages` =>
      `${API_BASE}/agents/runs/${runId}/messages`,
    /** POST: starts a new run of a failed run's agent with the same first message. */
    runAgain: (runId: string): `${typeof API_BASE}/agents/runs/${string}/run-again` =>
      `${API_BASE}/agents/runs/${encodeURIComponent(runId)}/run-again`,
    events: (runId: string): `${typeof API_BASE}/agents/runs/${string}/events` =>
      `${API_BASE}/agents/runs/${runId}/events`,
    /** GET: the run's grade per Grader; none until the run has ended. */
    grades: (runId: string): `${typeof API_BASE}/agents/runs/${string}/grades` =>
      `${API_BASE}/agents/runs/${runId}/grades`,
    /** GET: the runs of the run's link chain the caller may read, oldest first. */
    chain: (runId: string): `${typeof API_BASE}/agents/runs/${string}/chain` =>
      `${API_BASE}/agents/runs/${encodeURIComponent(runId)}/chain`,
    /** GET: what the run was started with; 404 when there is nothing to show. */
    configuration: (runId: string): `${typeof API_BASE}/agents/runs/${string}/configuration` =>
      `${API_BASE}/agents/runs/${encodeURIComponent(runId)}/configuration`,
    /** GET: the memories the run got, as it got them, and the one it proposed. */
    memories: (runId: string): `${typeof API_BASE}/agents/runs/${string}/memories` =>
      `${API_BASE}/agents/runs/${encodeURIComponent(runId)}/memories`,
  },

  evalCases: {
    /** PUT: changes a case. DELETE: removes it. */
    detail: (id: string): `${typeof API_BASE}/agents/eval-cases/${string}` =>
      `${API_BASE}/agents/eval-cases/${encodeURIComponent(id)}`,
    /** POST: makes the folder of a case again. */
    prepare: (id: string): `${typeof API_BASE}/agents/eval-cases/${string}/prepare` =>
      `${API_BASE}/agents/eval-cases/${encodeURIComponent(id)}/prepare`,
  },
  evalTrials: {
    /** GET: one comparison with its results. */
    detail: (id: string): `${typeof API_BASE}/agents/eval-trials/${string}` =>
      `${API_BASE}/agents/eval-trials/${encodeURIComponent(id)}`,
    /** POST: ends a comparison. */
    stop: (id: string): `${typeof API_BASE}/agents/eval-trials/${string}/stop` =>
      `${API_BASE}/agents/eval-trials/${encodeURIComponent(id)}/stop`,
  },

  /** The memories of an agent or a repository. */
  memories: {
    /** GET: the memories of one owner, and whether the caller may write them. */
    list: (owner: MemoryOwner): `${typeof API_BASE}/agents/memories?${string}` =>
      `${API_BASE}/agents/memories?${new URLSearchParams(owner).toString()}`,
    /** POST: adds a memory. */
    create: (): `${typeof API_BASE}/agents/memories` => `${API_BASE}/agents/memories`,
    /** PATCH: edits a memory or decides on it. */
    change: (id: string): `${typeof API_BASE}/agents/memories/${string}` =>
      `${API_BASE}/agents/memories/${encodeURIComponent(id)}`,
    /** GET: the repositories that have memories. */
    repositories: (): `${typeof API_BASE}/agents/memories/repositories` =>
      `${API_BASE}/agents/memories/repositories`,
    /** GET: the agents and repositories with proposals that wait for a person. */
    waiting: (): `${typeof API_BASE}/agents/memories/waiting` =>
      `${API_BASE}/agents/memories/waiting`,
    /** GET: the settings of the nightly tidying and its latest nights. PUT: changes the settings. */
    dreams: (): `${typeof API_BASE}/agents/memories/dreams` => `${API_BASE}/agents/memories/dreams`,
  },

  /**
   * `/api/usage/budget`
   *
   * GET — returns the caller's current monthly budget status (spend vs limit).
   *       Returns `{ monthly_budget_usd, current_spend_usd, spend_limit_reached, has_limit }`.
   */
  usageBudget: {
    GET: (): `${typeof API_BASE}/usage/budget` => `${API_BASE}/usage/budget`,
  },

  /**
   * `/api/catalog/pricing`
   *
   * GET — returns all model_pricing rows with synced, override, and effective
   *       price columns. Requires `platform:catalog:read` scope.
   */
  catalogPricing: {
    GET: (): `${typeof API_BASE}/catalog/pricing` => `${API_BASE}/catalog/pricing`,
  },

  /**
   * `/api/catalog/pricing/[provider]/[modelId]/override`
   *
   * PUT    — set one or more pricing override columns for a provider/model pair.
   * DELETE — clear all pricing overrides (revert to synced prices).
   */
  catalogPricingOverride: {
    PUT: (
      provider: string,
      modelId: string,
    ): `${typeof API_BASE}/catalog/pricing/${string}/${string}/override` =>
      `${API_BASE}/catalog/pricing/${encodeURIComponent(provider)}/${encodeURIComponent(modelId)}/override`,
    DELETE: (
      provider: string,
      modelId: string,
    ): `${typeof API_BASE}/catalog/pricing/${string}/${string}/override` =>
      `${API_BASE}/catalog/pricing/${encodeURIComponent(provider)}/${encodeURIComponent(modelId)}/override`,
  },

  /** The event history and its live stream, served by keelgate-events. Filters repeat. */
  events: {
    page: (params: URLSearchParams): `${typeof API_BASE}/events?${string}` =>
      `${API_BASE}/events?${params.toString()}`,
    stream: (params: URLSearchParams): `${typeof API_BASE}/events/stream?${string}` =>
      `${API_BASE}/events/stream?${params.toString()}`,
  },

  /** Imported and uploaded skills: their sources, previews and uploads. */
  skillSources: {
    list: (): `${typeof API_BASE}/skills/sources` => `${API_BASE}/skills/sources`,
    /** PUT changes and DELETE removes it. */
    detail: (slug: string): `${typeof API_BASE}/skills/sources/${string}` =>
      `${API_BASE}/skills/sources/${encodeURIComponent(slug)}`,
    check: (slug: string): `${typeof API_BASE}/skills/sources/${string}/check` =>
      `${API_BASE}/skills/sources/${encodeURIComponent(slug)}/check`,
    /** A skill as a ZIP file. */
    archive: (slug: string, path: string): `${typeof API_BASE}/skills/sources/${string}` =>
      `${API_BASE}/skills/sources/${encodeURIComponent(slug)}/archive/${path.split('/').map(encodeURIComponent).join('/')}`,
    /** DELETE removes one uploaded skill. */
    uploadedSkill: (name: string): `${typeof API_BASE}/skills/uploads/skills/${string}` =>
      `${API_BASE}/skills/uploads/skills/${encodeURIComponent(name)}`,
    uploadedPlugin: (name: string): `${typeof API_BASE}/skills/uploads/plugins/${string}` =>
      `${API_BASE}/skills/uploads/plugins/${encodeURIComponent(name)}`,
  },
  /** The plugins of the tenant's sources. */
  skillPlugins: {
    list: (params?: {
      search?: string;
      source?: string;
    }): `${typeof API_BASE}/skills/plugins${string}` => {
      const query = new URLSearchParams(
        Object.entries(params ?? {}).filter(([, value]) => value),
      ).toString();
      return `${API_BASE}/skills/plugins${query ? `?${query}` : ''}`;
    },
    detail: (source: string, name: string): `${typeof API_BASE}/skills/plugins/${string}` =>
      `${API_BASE}/skills/plugins/${encodeURIComponent(source)}/${encodeURIComponent(name)}`,
    file: (
      source: string,
      name: string,
      path: string,
    ): `${typeof API_BASE}/skills/plugins/${string}` =>
      `${API_BASE}/skills/plugins/${encodeURIComponent(source)}/${encodeURIComponent(name)}/file?${new URLSearchParams({ path })}`,
    /** PUT accepts hooks and local servers, or takes them back. */
    programs: (
      source: string,
      name: string,
    ): `${typeof API_BASE}/skills/plugins/${string}/programs` =>
      `${API_BASE}/skills/plugins/${encodeURIComponent(source)}/${encodeURIComponent(name)}/programs`,
    /** PUT changes option values. */
    options: (
      source: string,
      name: string,
    ): `${typeof API_BASE}/skills/plugins/${string}/options` =>
      `${API_BASE}/skills/plugins/${encodeURIComponent(source)}/${encodeURIComponent(name)}/options`,
    /** PUT connects a remote server to an MCP server and DELETE takes it back. */
    server: (
      source: string,
      name: string,
      server: string,
    ): `${typeof API_BASE}/skills/plugins/${string}` =>
      `${API_BASE}/skills/plugins/${encodeURIComponent(source)}/${encodeURIComponent(name)}/servers/${encodeURIComponent(server)}`,
  },
  /** The tenant's defaults for agents. */
  agentDefaults: {
    /** GET reads them and PUT changes them. */
    PATH: (): `${typeof API_BASE}/agent-defaults` => `${API_BASE}/agent-defaults`,
  },
  skillDrafts: {
    create: (): `${typeof API_BASE}/skills/drafts` => `${API_BASE}/skills/drafts`,
    /** The proxy leaves this address out, see src/proxy.ts. */
    upload: (): `${typeof API_BASE}/skills/uploads` => `${API_BASE}/skills/uploads`,
    detail: (id: string): `${typeof API_BASE}/skills/drafts/${string}` =>
      `${API_BASE}/skills/drafts/${encodeURIComponent(id)}`,
    plugin: (id: string, name: string): `${typeof API_BASE}/skills/drafts/${string}` =>
      `${API_BASE}/skills/drafts/${encodeURIComponent(id)}/plugins/${encodeURIComponent(name)}`,
    file: (
      id: string,
      plugin: string,
      skill: string,
      file: string,
    ): `${typeof API_BASE}/skills/drafts/${string}` =>
      `${API_BASE}/skills/drafts/${encodeURIComponent(id)}/plugins/${encodeURIComponent(plugin)}/file?${new URLSearchParams({ skill, file })}`,
    accept: (id: string): `${typeof API_BASE}/skills/drafts/${string}/accept` =>
      `${API_BASE}/skills/drafts/${encodeURIComponent(id)}/accept`,
  },

  /**
   * The integrations, one integration, its tenant members with their link state, and the steps
   * that create one in the console.
   */
  integrations: {
    list: (): `${typeof API_BASE}/integrations` => `${API_BASE}/integrations`,
    detail: (name: string): `${typeof API_BASE}/integrations/${string}` =>
      `${API_BASE}/integrations/${encodeURIComponent(name)}`,
    /** One page of members. An empty `search` or `state` is left out. */
    members: (
      name: string,
      query: { search: string; state: string; page: number },
    ): `${typeof API_BASE}/integrations/${string}/members?${string}` => {
      const qs = new URLSearchParams({ page: String(query.page) });
      if (query.search) qs.set('search', query.search);
      if (query.state) qs.set('state', query.state);
      return `${API_BASE}/integrations/${encodeURIComponent(name)}/members?${qs.toString()}`;
    },
    /** DELETE removes the signed-in person's link. */
    link: (name: string): `${typeof API_BASE}/integrations/${string}/link` =>
      `${API_BASE}/integrations/${encodeURIComponent(name)}/link`,
    /** POST starts linking and returns the outside system's sign-in URL. */
    linkStart: (name: string): `${typeof API_BASE}/integrations/${string}/link/start` =>
      `${API_BASE}/integrations/${encodeURIComponent(name)}/link/start`,
    /** PUT replaces credentials. */
    credentials: (name: string): `${typeof API_BASE}/integrations/${string}/credentials` =>
      `${API_BASE}/integrations/${encodeURIComponent(name)}/credentials`,
    /** GET lists the unfinished setups. */
    setups: (): `${typeof API_BASE}/integrations/setups` => `${API_BASE}/integrations/setups`,
    /** DELETE cancels an unfinished setup. */
    setup: (id: string): `${typeof API_BASE}/integrations/setups/${string}` =>
      `${API_BASE}/integrations/setups/${encodeURIComponent(id)}`,
    /** POST starts the setup of a provider with a form. Kept off `/integrations`, where names are. */
    startSetup: (provider: string): `${typeof API_BASE}/integration-setups/${string}` =>
      `${API_BASE}/integration-setups/${encodeURIComponent(provider)}`,
    /** POST takes the form and creates the integration. */
    finishSetup: (
      provider: string,
      id: string,
    ): `${typeof API_BASE}/integration-setups/${string}/${string}/finish` =>
      `${API_BASE}/integration-setups/${encodeURIComponent(provider)}/${encodeURIComponent(id)}/finish`,
    startGithubSetup: (): `${typeof API_BASE}/integrations/github/setups` =>
      `${API_BASE}/integrations/github/setups`,
    exchangeGithubSetup: (): `${typeof API_BASE}/integrations/github/setups/exchange` =>
      `${API_BASE}/integrations/github/setups/exchange`,
    finishGithubSetup: (
      id: string,
    ): `${typeof API_BASE}/integrations/github/setups/${string}/finish` =>
      `${API_BASE}/integrations/github/setups/${encodeURIComponent(id)}/finish`,
  },

  /** Console connections, MCP servers and OAuth clients. Lists are read on the server. */
  consoleItems: {
    create: (kind: ConsoleItemKind): `${typeof API_BASE}/${ConsoleItemKind}` =>
      `${API_BASE}/${kind}`,
    item: (
      kind: ConsoleItemKind,
      name: string,
    ): `${typeof API_BASE}/${ConsoleItemKind}/${string}` =>
      `${API_BASE}/${kind}/${encodeURIComponent(name)}`,
    /** POST tests an MCP server. */
    testMcpServer: (): `${typeof API_BASE}/mcp-server-test` => `${API_BASE}/mcp-server-test`,
  },

  /** The pause of new runs: PUT turns it on and DELETE ends it. */
  runPause: {
    /** `atWork` asks for the runs at work too, for who may read the platform settings. */
    status: (atWork = false): `${typeof API_BASE}/run-pause${string}` =>
      `${API_BASE}/run-pause${atWork ? '?at_work=1' : ''}`,
  },

  platformSettings: {
    list: (): `${typeof API_BASE}/platform-settings` => `${API_BASE}/platform-settings`,
    /** PUT saves one setting and DELETE goes back to its default. */
    setting: (key: string): `${typeof API_BASE}/platform-settings/${string}` =>
      `${API_BASE}/platform-settings/${encodeURIComponent(key)}`,
    /** POST stores a logo, favicon or font for the theme. */
    themeAssets: (): `${typeof API_BASE}/platform-settings/theme-assets` =>
      `${API_BASE}/platform-settings/theme-assets`,
  },

  /** The signed-in person's linked accounts, and the route an outside sign-in returns to. */
  integrationLinks: {
    list: (): `${typeof API_BASE}/integration-links` => `${API_BASE}/integration-links`,
    callback: (): `${typeof API_BASE}/integration-links/callback` =>
      `${API_BASE}/integration-links/callback`,
  },

  /**
   * `/api/skills`
   *
   * GET: one page of the skills of every source in title order, for the bundle wizard's picker.
   */
  skills: {
    GET: (params: { search: string; page: number }): `${typeof API_BASE}/skills?${string}` => {
      const qs = new URLSearchParams({ page: String(params.page) });
      if (params.search) qs.set('search', params.search);
      return `${API_BASE}/skills?${qs.toString()}`;
    },
  },

  /**
   * `/api/skills/library`
   *
   * GET: one page of the library, skills and plugins in one order. `query` is the library's own
   * query string, with its leading `?` when it is not empty.
   */
  skillLibrary: {
    GET: (query: string): `${typeof API_BASE}/skills/library${string}` =>
      `${API_BASE}/skills/library${query}`,
  },

  /**
   * `/api/skills/file`
   *
   * GET: one supporting file of a skill, loaded when the user selects it.
   */
  skillFile: {
    GET: (params: {
      marketplace: string;
      path: string;
      file: string;
    }): `${typeof API_BASE}/skills/file?${string}` =>
      `${API_BASE}/skills/file?${new URLSearchParams(params).toString()}`,
  },

  /**
   * `/api/skills/bundles`
   *
   * GET: the tenant's skill bundles, each with the number of agents it is assigned to.
   * POST: create a bundle.
   */
  skillBundles: {
    GET: (): `${typeof API_BASE}/skills/bundles` => `${API_BASE}/skills/bundles`,
    POST: (): `${typeof API_BASE}/skills/bundles` => `${API_BASE}/skills/bundles`,
  },

  /**
   * `/api/skills/bundles/:slug`
   *
   * PATCH: change a bundle. DELETE: delete it.
   */
  skillBundle: {
    PATCH: (slug: string): `${typeof API_BASE}/skills/bundles/${string}` =>
      `${API_BASE}/skills/bundles/${encodeURIComponent(slug)}`,
    DELETE: (slug: string): `${typeof API_BASE}/skills/bundles/${string}` =>
      `${API_BASE}/skills/bundles/${encodeURIComponent(slug)}`,
  },
} as const;

/**
 * The union of all BFF API route path strings producible by `ApiRoute`.
 *
 * Use this type when you need to accept or store an API route value outside
 * of a direct `ApiRoute.*.*()` call.
 */
export type ApiRoutePath =
  | ReturnType<(typeof ApiRoute)['health']['GET']>
  | ReturnType<(typeof ApiRoute)['identityHealth']['GET']>
  | ReturnType<(typeof ApiRoute)['identityUsers']['GET']>
  | ReturnType<(typeof ApiRoute)['logout']['POST']>
  | ReturnType<(typeof ApiRoute)['session']['POST']>
  | ReturnType<(typeof ApiRoute)['session']['GET']>
  | ReturnType<(typeof ApiRoute)['discover']['PATH']>
  | `${typeof AUTH_BASE}/discover?email=${string}`
  | ReturnType<(typeof ApiRoute)['models']['GET']>
  | ReturnType<(typeof ApiRoute)['policyStats']['GET']>
  | ReturnType<(typeof ApiRoute)['policyGrants']['GET']>
  | ReturnType<(typeof ApiRoute)['policyGrants']['POST']>
  | ReturnType<(typeof ApiRoute)['policyGrant']['DELETE']>
  | ReturnType<(typeof ApiRoute)['policyRoles']['GET']>
  | ReturnType<(typeof ApiRoute)['policyRoles']['PUT']>
  | ReturnType<(typeof ApiRoute)['policyRole']['DELETE']>
  | ReturnType<(typeof ApiRoute)['policyVocabulary']['GET']>
  | ReturnType<(typeof ApiRoute)['policyRoutes']['GET']>
  | ReturnType<(typeof ApiRoute)['policyExplain']['GET']>
  | ReturnType<(typeof ApiRoute)['policySimulate']['POST']>
  | ReturnType<(typeof ApiRoute)['usage']['GET']>
  | ReturnType<(typeof ApiRoute)['usageStats']['GET']>
  | ReturnType<(typeof ApiRoute)['events']['page']>
  | ReturnType<(typeof ApiRoute)['events']['stream']>
  | ReturnType<(typeof ApiRoute)['integrations']['list']>
  | ReturnType<(typeof ApiRoute)['integrations']['detail']>
  | ReturnType<(typeof ApiRoute)['integrations']['members']>
  | ReturnType<(typeof ApiRoute)['integrations']['link']>
  | ReturnType<(typeof ApiRoute)['integrations']['linkStart']>
  | ReturnType<(typeof ApiRoute)['integrations']['credentials']>
  | ReturnType<(typeof ApiRoute)['integrations']['setups']>
  | ReturnType<(typeof ApiRoute)['integrations']['setup']>
  | ReturnType<(typeof ApiRoute)['integrations']['startGithubSetup']>
  | ReturnType<(typeof ApiRoute)['integrations']['exchangeGithubSetup']>
  | ReturnType<(typeof ApiRoute)['integrations']['finishGithubSetup']>
  | ReturnType<(typeof ApiRoute)['integrationLinks']['list']>
  | ReturnType<(typeof ApiRoute)['integrationLinks']['callback']>
  | ReturnType<(typeof ApiRoute)['skills']['GET']>
  | ReturnType<(typeof ApiRoute)['skillLibrary']['GET']>
  | ReturnType<(typeof ApiRoute)['skillFile']['GET']>
  | ReturnType<(typeof ApiRoute)['skillBundles']['GET']>
  | ReturnType<(typeof ApiRoute)['skillBundle']['PATCH']>
  | ReturnType<(typeof ApiRoute)['usageBudget']['GET']>
  | ReturnType<(typeof ApiRoute)['catalogPricing']['GET']>
  | ReturnType<(typeof ApiRoute)['catalogPricingOverride']['PUT']>
  | ReturnType<(typeof ApiRoute)['catalogPricingOverride']['DELETE']>
  | ReturnType<(typeof ApiRoute)['agentTypes']['list']>
  | ReturnType<(typeof ApiRoute)['agentTypes']['create']>
  | ReturnType<(typeof ApiRoute)['agentTypes']['detail']>
  | ReturnType<(typeof ApiRoute)['agentTypes']['delete']>
  | ReturnType<(typeof ApiRoute)['agentTypes']['effectiveAccess']>
  | ReturnType<(typeof ApiRoute)['agentTypes']['previewEffectiveAccess']>
  | ReturnType<(typeof ApiRoute)['agentTypes']['overview']>
  | ReturnType<(typeof ApiRoute)['agentTypes']['graders']>
  | ReturnType<(typeof ApiRoute)['agentTypes']['grader']>
  | ReturnType<(typeof ApiRoute)['agentTypes']['graderModels']>
  | ReturnType<(typeof ApiRoute)['agentTypes']['configurations']>
  | ReturnType<(typeof ApiRoute)['agentTypes']['restoreConfiguration']>
  | ReturnType<(typeof ApiRoute)['sandboxServices']['list']>
  | ReturnType<(typeof ApiRoute)['sandboxServices']['check']>
  | ReturnType<(typeof ApiRoute)['sandboxServices']['detail']>
  | ReturnType<(typeof ApiRoute)['sandboxServices']['recheck']>
  | ReturnType<(typeof ApiRoute)['environmentSuggestions']['suggest']>
  | ReturnType<(typeof ApiRoute)['environmentSuggestions']['repositories']>
  | ReturnType<(typeof ApiRoute)['sandboxImages']['list']>
  | ReturnType<(typeof ApiRoute)['sandboxImages']['check']>
  | ReturnType<(typeof ApiRoute)['sandboxImages']['detail']>
  | ReturnType<(typeof ApiRoute)['sandboxImages']['recheck']>
  | ReturnType<(typeof ApiRoute)['environments']['list']>
  | ReturnType<(typeof ApiRoute)['environments']['create']>
  | ReturnType<(typeof ApiRoute)['environments']['detail']>
  | ReturnType<(typeof ApiRoute)['environments']['delete']>
  | ReturnType<(typeof ApiRoute)['runs']['list']>
  | ReturnType<(typeof ApiRoute)['runs']['stream']>
  | ReturnType<(typeof ApiRoute)['runs']['listForType']>
  | ReturnType<(typeof ApiRoute)['runs']['stats']>
  | ReturnType<(typeof ApiRoute)['runs']['start']>
  | ReturnType<(typeof ApiRoute)['runs']['detail']>
  | ReturnType<(typeof ApiRoute)['runs']['terminate']>
  | ReturnType<(typeof ApiRoute)['runs']['messages']>
  | ReturnType<(typeof ApiRoute)['runs']['runAgain']>
  | ReturnType<(typeof ApiRoute)['runs']['events']>
  | ReturnType<(typeof ApiRoute)['runs']['grades']>
  | ReturnType<(typeof ApiRoute)['runs']['configuration']>
  | ReturnType<(typeof ApiRoute)['runs']['memories']>
  | ReturnType<(typeof ApiRoute)['memories']['list']>
  | ReturnType<(typeof ApiRoute)['memories']['create']>
  | ReturnType<(typeof ApiRoute)['memories']['change']>
  | ReturnType<(typeof ApiRoute)['memories']['repositories']>
  | ReturnType<(typeof ApiRoute)['memories']['waiting']>
  | ReturnType<(typeof ApiRoute)['memories']['dreams']>
  | ReturnType<(typeof ApiRoute)['agentTypes']['evals']>
  | ReturnType<(typeof ApiRoute)['agentTypes']['evalGate']>
  | ReturnType<(typeof ApiRoute)['agentTypes']['evalCases']>
  | ReturnType<(typeof ApiRoute)['agentTypes']['evalTrials']>
  | ReturnType<(typeof ApiRoute)['evalCases']['detail']>
  | ReturnType<(typeof ApiRoute)['evalCases']['prepare']>
  | ReturnType<(typeof ApiRoute)['evalTrials']['detail']>
  | ReturnType<(typeof ApiRoute)['evalTrials']['stop']>
  | string; // analyticsMe, analytics, analyticsPrincipals, analyticsPrincipalById include dynamic query strings
