// ── Environments API — client-side BFF calls ──────────────────────────────────
//
// All functions call the BFF routes under /api/agents/environments. Never
// throws — callers pattern-match on the returned `error` field.

import { declarativeRefusal, writeErrorMessage } from '@keelgate/lib/declarative';
import { ApiRoute } from '@keelgate/lib/routing/api-routes';
import type {
  AgentType,
  Connector,
  EffectiveAccess,
  EffectiveAccessPreviewRequest,
  Environment,
  EnvironmentRequest,
  SetupResult,
} from '@keelgate/shared/api';
import { toEnvironmentRow } from '../_types';
import type { EnvironmentRow } from '../_types';

// ── fetchEnvironments ─────────────────────────────────────────────────────────

export async function fetchEnvironments(): Promise<{
  data: EnvironmentRow[];
  error: string | null;
}> {
  let res: Response;
  try {
    res = await fetch(ApiRoute.environments.list(), { cache: 'no-store' });
  } catch {
    return { data: [], error: 'Network error: could not reach the server.' };
  }
  if (!res.ok) {
    const body = await res.json().catch(() => ({}) as { message?: string });
    return {
      data: [],
      error: (body as { message?: string }).message ?? `Request failed (${res.status})`,
    };
  }
  const body = (await res.json()) as { data: Environment[] };
  return { data: (body.data ?? []).map(toEnvironmentRow), error: null };
}

// ── createEnvironment ─────────────────────────────────────────────────────────

export async function createEnvironment(
  payload: EnvironmentRequest,
): Promise<{ environment: EnvironmentRow | null; error: string | null }> {
  let res: Response;
  try {
    res = await fetch(ApiRoute.environments.create(), {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(payload),
    });
  } catch {
    return { environment: null, error: 'Network error: could not reach the server.' };
  }
  if (!res.ok) {
    const body = await res.json().catch(() => ({}) as { message?: string });
    return {
      environment: null,
      error: writeErrorMessage(res.status, body),
    };
  }
  const body = (await res.json()) as { data: Environment };
  return { environment: toEnvironmentRow(body.data), error: null };
}

// ── updateEnvironment ─────────────────────────────────────────────────────────

export async function updateEnvironment(
  id: string,
  payload: EnvironmentRequest,
): Promise<{ environment: EnvironmentRow | null; error: string | null }> {
  let res: Response;
  try {
    res = await fetch(ApiRoute.environments.detail(id), {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(payload),
    });
  } catch {
    return { environment: null, error: 'Network error: could not reach the server.' };
  }
  if (!res.ok) {
    const body = await res.json().catch(() => ({}) as { message?: string });
    return {
      environment: null,
      error: writeErrorMessage(res.status, body),
    };
  }
  const body = (await res.json()) as { data: Environment };
  return { environment: toEnvironmentRow(body.data), error: null };
}

// ── previewEnvironmentAccess ──────────────────────────────────────────────────

// Resolves the effective-access view for a draft environment through the agent-types preview,
// since an environment's hosts and connectors grant what an agent's own would.
export async function previewEnvironmentAccess(body: {
  egressHosts: string[];
  connectors: Connector[];
}): Promise<{ access: EffectiveAccess | null; error: string | null }> {
  const request: EffectiveAccessPreviewRequest = {
    connectivity: { mode: 'whitelist', hosts: body.egressHosts },
    connectors: body.connectors,
  };
  let res: Response;
  try {
    res = await fetch(ApiRoute.agentTypes.previewEffectiveAccess(), {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(request),
      cache: 'no-store',
    });
  } catch {
    return { access: null, error: 'Network error: could not reach the server.' };
  }
  if (!res.ok) {
    const errBody = await res.json().catch(() => ({}) as { message?: string });
    return {
      access: null,
      error: (errBody as { message?: string }).message ?? `Request failed (${res.status})`,
    };
  }
  const okBody = (await res.json()) as { data: EffectiveAccess };
  return { access: okBody.data, error: null };
}

// ── deleteEnvironment ─────────────────────────────────────────────────────────

/** Shown when the API refuses to delete an environment that agents still use. */
const ENVIRONMENT_IN_USE_MESSAGE =
  'This environment is attached to an agent. Detach it from every agent, then delete it.';

export async function deleteEnvironment(id: string): Promise<{ error: string | null }> {
  let res: Response;
  try {
    res = await fetch(ApiRoute.environments.delete(id), { method: 'DELETE' });
  } catch {
    return { error: 'Network error: could not reach the server.' };
  }
  if (!res.ok) {
    const body = await res.json().catch(() => ({}) as { message?: string });
    if (res.status === 409 && declarativeRefusal((body as { code?: unknown }).code) === null) {
      return { error: ENVIRONMENT_IN_USE_MESSAGE };
    }
    return { error: writeErrorMessage(res.status, body) };
  }
  return { error: null };
}

// ── Setup results ─────────────────────────────────────────────────────────────

const UNREACHABLE = 'Network error: could not reach the server.';

export async function fetchSetupResults(
  id: string,
): Promise<{ results: SetupResult[]; error: string | null }> {
  try {
    const res = await fetch(ApiRoute.environments.setup(id), { cache: 'no-store' });
    const body = (await res.json().catch(() => ({}))) as {
      data?: SetupResult[];
      message?: string;
    };
    if (!res.ok) return { results: [], error: body.message ?? `Request failed (${res.status})` };
    return { results: body.data ?? [], error: null };
  } catch {
    return { results: [], error: UNREACHABLE };
  }
}

export async function clearSetupResults(id: string): Promise<{ error: string | null }> {
  try {
    const res = await fetch(ApiRoute.environments.setup(id), { method: 'DELETE' });
    if (res.ok) return { error: null };
    const body = await res.json().catch(() => ({}));
    return { error: writeErrorMessage(res.status, body) };
  } catch {
    return { error: UNREACHABLE };
  }
}

/** The agents by id, to name them in the results. Empty for a person who may not list them. */
export async function fetchAgentsById(): Promise<Map<string, AgentType>> {
  try {
    const res = await fetch(ApiRoute.agentTypes.list(), { cache: 'no-store' });
    if (!res.ok) return new Map();
    const body = (await res.json()) as { data?: AgentType[] };
    return new Map((body.data ?? []).map((a) => [a.id, a]));
  } catch {
    return new Map();
  }
}
