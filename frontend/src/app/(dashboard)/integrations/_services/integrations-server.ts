import 'server-only';

import { agentsClient } from '@keelgate/server/agents-client';
import { ApiError, keelgateClient } from '@keelgate/server/client';
import { segment } from '@keelgate/server/path-segment';
import type {
  GithubSetupExchange,
  GithubSetupFinish,
  GithubSetupStart,
  Integration,
  IntegrationLinkCounts,
  IntegrationMembersResponse,
  IntegrationSetupsResponse,
  ProviderSetup,
  ProviderSetupFinish,
  IntegrationsResponse,
} from '@keelgate/shared/api';
import { MEMBERS_PAGE_SIZE } from '../_types';
import type { IntegrationsList, MembersQuery } from '../_types';

/**
 * The tenant's integrations from keelgate-agents, with the linked-people counts from
 * identity. The counts need `identity:users:read`; without them the list still
 * loads and `linkCounts` is null. A refused or failed list throws its ApiError.
 */
export async function loadIntegrations(accessToken: string): Promise<IntegrationsList> {
  const [list, linkCounts] = await Promise.all([
    agentsClient(accessToken).get<IntegrationsResponse>('/api/v1/integrations'),
    loadLinkCounts(accessToken),
  ]);
  return {
    integrations: list?.integrations ?? [],
    linkCounts,
    apiAuthoring: list?.api_authoring ?? false,
  };
}

async function loadLinkCounts(accessToken: string): Promise<IntegrationLinkCounts | null> {
  try {
    const counts = await keelgateClient.get<IntegrationLinkCounts>(
      '/identity/integration-link-counts',
      { Authorization: `Bearer ${accessToken}` },
    );
    return counts ?? null;
  } catch {
    // A refusal, an outage and a timeout all leave the list without its people column.
    return null;
  }
}

/** One integration. An unknown name throws a 404 ApiError. */
export async function loadIntegration(accessToken: string, name: string): Promise<Integration> {
  const integration = await agentsClient(accessToken).get<Integration>(
    `/api/v1/integrations/${segment(name)}`,
  );
  if (!integration) throw new ApiError(502, 'UPSTREAM_ERROR', 'empty integration response');
  return integration;
}

/**
 * One page of the tenant's members with their link state for one integration.
 * Identity does the search, the filter and the paging.
 */
export async function loadIntegrationMembers(
  accessToken: string,
  name: string,
  query: MembersQuery,
): Promise<IntegrationMembersResponse> {
  const params = new URLSearchParams({
    page: String(query.page),
    limit: String(MEMBERS_PAGE_SIZE),
  });
  if (query.search) params.set('search', query.search);
  if (query.state) params.set('state', query.state);
  const data = await keelgateClient.get<IntegrationMembersResponse>(
    `/identity/integrations/${encodeURIComponent(name)}/members?${params.toString()}`,
    { Authorization: `Bearer ${accessToken}` },
  );
  if (!data) throw new ApiError(502, 'UPSTREAM_ERROR', 'empty members response');
  return data;
}

/** A write that makes keelgate-agents call the provider waits longer than a read. */
const PROVIDER_CALL_TIMEOUT_MS = 30_000;

function answer<T>(value: T | undefined): T {
  if (value === undefined) throw new ApiError(502, 'UPSTREAM_ERROR', 'empty integration response');
  return value;
}

/*
 * The bodies below go to keelgate-agents as the browser sent them: it validates them. Some carry a
 * credential, so nothing here logs one.
 */

export async function loadIntegrationSetups(
  accessToken: string,
): Promise<IntegrationSetupsResponse> {
  const list = await agentsClient(accessToken).get<IntegrationSetupsResponse>(
    '/api/v1/integrations/setups',
  );
  return { setups: list?.setups ?? [] };
}

export async function startGithubSetup(
  accessToken: string,
  body: unknown,
): Promise<GithubSetupStart> {
  return answer(
    await agentsClient(accessToken).post<GithubSetupStart>(
      '/api/v1/integrations/github/setups',
      body,
    ),
  );
}

/** The providers with a form. A segment that is none of them never reaches keelgate-agents. */
const FORM_PROVIDERS = ['slack', 'gitlab', 'plane', 'atlassian', 'servicenow'];

function formProvider(provider: string): string {
  if (!FORM_PROVIDERS.includes(provider)) throw new ApiError(404, 'not_found', 'unknown provider');
  return provider;
}

export async function startProviderSetup(
  accessToken: string,
  provider: string,
  body: unknown,
): Promise<ProviderSetup> {
  return answer(
    await agentsClient(accessToken).post<ProviderSetup>(
      `/api/v1/integrations/${formProvider(provider)}/setups`,
      body,
    ),
  );
}

export async function finishProviderSetup(
  accessToken: string,
  provider: string,
  id: string,
  body: unknown,
): Promise<ProviderSetupFinish> {
  return answer(
    await agentsClient(accessToken).post<ProviderSetupFinish>(
      `/api/v1/integrations/${formProvider(provider)}/setups/${segment(id)}/finish`,
      body,
      PROVIDER_CALL_TIMEOUT_MS,
    ),
  );
}

export async function exchangeGithubSetup(
  accessToken: string,
  body: unknown,
): Promise<GithubSetupExchange> {
  return answer(
    await agentsClient(accessToken).post<GithubSetupExchange>(
      '/api/v1/integrations/github/setups/exchange',
      body,
      PROVIDER_CALL_TIMEOUT_MS,
    ),
  );
}

export async function finishGithubSetup(
  accessToken: string,
  id: string,
): Promise<GithubSetupFinish> {
  return answer(
    await agentsClient(accessToken).post<GithubSetupFinish>(
      `/api/v1/integrations/github/setups/${segment(id)}/finish`,
      {},
      PROVIDER_CALL_TIMEOUT_MS,
    ),
  );
}

export async function cancelIntegrationSetup(accessToken: string, id: string): Promise<void> {
  await agentsClient(accessToken).delete(`/api/v1/integrations/setups/${segment(id)}`);
}

export async function updateIntegration(
  accessToken: string,
  name: string,
  body: unknown,
): Promise<Integration> {
  return answer(
    await agentsClient(accessToken).put<Integration>(`/api/v1/integrations/${segment(name)}`, body),
  );
}

export async function replaceIntegrationCredentials(
  accessToken: string,
  name: string,
  body: unknown,
): Promise<Integration> {
  return answer(
    await agentsClient(accessToken).put<Integration>(
      `/api/v1/integrations/${segment(name)}/credentials`,
      body,
      PROVIDER_CALL_TIMEOUT_MS,
    ),
  );
}

export async function deleteIntegration(accessToken: string, name: string): Promise<void> {
  await agentsClient(accessToken).delete(`/api/v1/integrations/${segment(name)}`);
}
