import 'server-only';
import { config } from '@keelgate/server/config';
import { ApiError } from './client';
import type {
  Environment,
  EnvironmentRequest,
  EnvironmentSizeReport,
  SandboxImage,
  SetupResult,
  SoftwareCatalog,
} from '@keelgate/shared/api';
import { segment } from '@keelgate/server/path-segment';

// ---------------------------------------------------------------------------
// Core fetch helper
// ---------------------------------------------------------------------------

const UPSTREAM_TIMEOUT_MS = 10_000;

/**
 * keelgate-agents serves environments and sandbox images over the mesh. The session
 * token is forwarded and keelgate-agents scopes every result to the caller's tenant.
 */
async function request<T>(
  path: string,
  accessToken: string,
  options: { method?: string; body?: unknown } = {},
): Promise<T | undefined> {
  const { method = 'GET', body } = options;
  const url = `${config.keelgateAgentsUrl}/${path.replace(/^\//, '')}`;

  const response = await fetch(url, {
    method,
    headers: {
      ...(body !== undefined ? { 'Content-Type': 'application/json' } : {}),
      Accept: 'application/json',
      Authorization: `Bearer ${accessToken}`,
    },
    body: body !== undefined ? JSON.stringify(body) : undefined,
    cache: 'no-store',
    signal: AbortSignal.timeout(UPSTREAM_TIMEOUT_MS),
  });

  if (!response.ok) {
    const errJson = await response.json().catch(() => ({}));
    const err = errJson as { code?: string; message?: string };
    throw new ApiError(response.status, err.code ?? 'UNKNOWN', err.message ?? response.statusText);
  }

  if (response.status === 204 || response.headers.get('Content-Length') === '0') {
    return undefined;
  }

  return (await response.json()) as T;
}

// ---------------------------------------------------------------------------
// Public API surface
// ---------------------------------------------------------------------------

/** Lists the caller's tenant's environments from keelgate-agents. */
export async function listEnvironments(accessToken: string): Promise<Environment[]> {
  const body = await request<{ environments?: Environment[] }>('/api/v1/environments', accessToken);
  return body?.environments ?? [];
}

/** Creates an environment (201). */
export async function createEnvironment(
  accessToken: string,
  payload: EnvironmentRequest,
): Promise<Environment | undefined> {
  return request<Environment>('/api/v1/environments', accessToken, {
    method: 'POST',
    body: payload,
  });
}

/** Replaces an environment in full (PUT, 200). */
export async function updateEnvironment(
  accessToken: string,
  id: string,
  payload: EnvironmentRequest,
): Promise<Environment | undefined> {
  return request<Environment>(`/api/v1/environments/${segment(id)}`, accessToken, {
    method: 'PUT',
    body: payload,
  });
}

/** Deletes an environment (204). */
export async function deleteEnvironment(accessToken: string, id: string): Promise<void> {
  await request<void>(`/api/v1/environments/${segment(id)}`, accessToken, { method: 'DELETE' });
}

/** What the setup script of an environment did, one result for each agent. */
export async function getEnvironmentSetups(
  accessToken: string,
  id: string,
): Promise<SetupResult[]> {
  const body = await request<{ results?: SetupResult[] }>(
    `/api/v1/environments/${segment(id)}/setup`,
    accessToken,
  );
  return body?.results ?? [];
}

/** Clears what the setup script of an environment kept, so that the next run runs it again (204). */
export async function clearEnvironmentSetups(accessToken: string, id: string): Promise<void> {
  await request<void>(`/api/v1/environments/${segment(id)}/setup`, accessToken, {
    method: 'DELETE',
  });
}

/** Lists the sandbox images registered in the caller's tenant, with their validity. */
export async function listSandboxImages(accessToken: string): Promise<SandboxImage[]> {
  const body = await request<{ sandbox_images?: SandboxImage[] }>(
    '/api/v1/sandbox-images',
    accessToken,
  );
  return body?.sandbox_images ?? [];
}

/** Reads the default and maximum environment sizes, the presets and what the server has. */
export async function getEnvironmentSizes(
  accessToken: string,
): Promise<EnvironmentSizeReport | null> {
  return (await request<EnvironmentSizeReport>('/api/v1/environment-sizes', accessToken)) ?? null;
}

/** Reads the software catalogue and its templates. */
export async function getEnvironmentSoftware(accessToken: string): Promise<SoftwareCatalog | null> {
  return (await request<SoftwareCatalog>('/api/v1/environment-software', accessToken)) ?? null;
}
