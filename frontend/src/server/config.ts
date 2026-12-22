/**
 * Server-side environment configuration.
 *
 * This module is intentionally server-only — it reads env vars that must
 * never be bundled into the browser. Import it only from API routes, Server
 * Components, or server actions.
 */
import 'server-only';

function requireEnv(key: string, options?: { minLength?: number }): string {
  const value = process.env[key];
  if (!value) {
    throw new Error(`Missing required environment variable: ${key}`);
  }
  if (options?.minLength !== undefined && value.length < options.minLength) {
    throw new Error(`Environment variable ${key} must be at least ${options.minLength} characters`);
  }
  return value;
}

export const config = {
  /**
   * Base URL of the Go control plane API.
   * Used exclusively by BFF API routes — never sent to the browser.
   */
  keelgateApiUrl: requireEnv('KEELGATE_API_URL').replace(/\/$/, ''),

  /**
   * Base URL of the triggers service (port 8097).
   * Triggers moved out of identity into keelgate-triggers, so trigger, source and
   * delivery routes address it directly rather than via KEELGATE_API_URL.
   * Used exclusively by BFF API routes — never sent to the browser.
   */
  keelgateTriggersUrl: requireEnv('KEELGATE_TRIGGERS_URL').replace(/\/$/, ''),

  /**
   * Base URL of the Go inference gateway (port 8081).
   * Used exclusively by BFF API routes — never sent to the browser.
   */
  inferenceGatewayUrl: requireEnv('INFERENCE_GATEWAY_URL').replace(/\/$/, ''),

  /**
   * Base URL of the policy authorization API on policy-service (port 8084).
   * Used by the BFF to fetch the principal's effective scope set on login
   * and token refresh. Never sent to the browser.
   */
  policyGatewayUrl: requireEnv('POLICY_GATEWAY_URL').replace(/\/$/, ''),

  /**
   * Base URL of the policy service PAP (port 8083).
   * Used by the BFF to proxy grant/role/vocabulary/route admin endpoints.
   * Never sent to the browser.
   */
  policyServiceUrl: requireEnv('POLICY_SERVICE_URL').replace(/\/$/, ''),

  /**
   * Base URL of the keelgate-agents service.
   * Used by BFF routes for agent type and run CRUD + SSE proxy.
   * Never sent to the browser.
   */
  keelgateAgentsUrl: requireEnv('KEELGATE_AGENTS_URL').replace(/\/$/, ''),

  /**
   * Base URL of the MCP tool-gateway (proxy deployment, port 8096). The BFF
   * reads its read-only tool catalog (GET /v1/catalog). Never sent to the browser.
   */
  toolGatewayUrl: requireEnv('TOOL_GATEWAY_URL').replace(/\/$/, ''),

  /**
   * Base URL of the skills-service (port 8098), including its `/v1` base
   * path. The BFF reads Marketplaces, their skills and skill files from it.
   * Never sent to the browser.
   */
  skillsServiceUrl: requireEnv('SKILLS_SERVICE_URL').replace(/\/$/, ''),

  /**
   * Base URL of keelgate-events (port 8099), including its `/v1` base path. The BFF
   * reads event type schemas and the event history from it and proxies the event
   * stream. Never sent to the browser.
   */
  keelgateEventsUrl: requireEnv('KEELGATE_EVENTS_URL').replace(/\/$/, ''),

  /**
   * Secret used to sign/verify session tokens.
   * Lazy — only validated when the session layer first accesses it.
   */
  get sessionSecret() {
    return requireEnv('BFF_SESSION_SECRET', { minLength: 32 });
  },
} as const;
