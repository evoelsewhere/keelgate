/** The routes of keelgate-agents for a team's own services and for suggestions. Server-side only. */
import 'server-only';

import { agentsRequest } from '@keelgate/server/agents-write';
import { segment } from '@keelgate/server/path-segment';
import type {
  EnvironmentSuggestion,
  SuggestionRequest,
  TeamService,
  TeamServiceCheck,
  TeamServiceRequest,
  TeamServicesResponse,
} from '@keelgate/shared/api';

/** A write reads the image from its registry, which may take up to 30 seconds. */
const REGISTRY_TIMEOUT_MS = 40_000;
/** A repository is downloaded and read, which keelgate-agents gives 45 seconds. */
const SUGGEST_TIMEOUT_MS = 50_000;

const SERVICES = '/api/v1/sandbox-services';
const SUGGESTIONS = '/api/v1/environment-suggestions';

export async function listServices(accessToken: string): Promise<TeamServicesResponse> {
  const body = await agentsRequest<TeamServicesResponse>(SERVICES, accessToken);
  return { services: body?.services ?? [], api_authoring: body?.api_authoring ?? true };
}

const write = <T>(accessToken: string, path: string, method: string, body?: unknown) =>
  agentsRequest<T>(path, accessToken, { method, body, timeoutMs: REGISTRY_TIMEOUT_MS });

export const createService = (accessToken: string, body: TeamServiceRequest) =>
  write<TeamService>(accessToken, SERVICES, 'POST', body);

export const checkServiceReference = (accessToken: string, body: TeamServiceRequest) =>
  write<TeamServiceCheck>(accessToken, `${SERVICES}/check`, 'POST', body);

export const updateService = (accessToken: string, name: string, body: TeamServiceRequest) =>
  write<TeamService>(accessToken, `${SERVICES}/${segment(name)}`, 'PATCH', body);

export const recheckService = (accessToken: string, name: string) =>
  write<TeamService>(accessToken, `${SERVICES}/${segment(name)}/check`, 'POST');

export const deleteService = (accessToken: string, name: string) =>
  write<void>(accessToken, `${SERVICES}/${segment(name)}`, 'DELETE');

export const suggestEnvironment = (accessToken: string, body: SuggestionRequest) =>
  agentsRequest<EnvironmentSuggestion>(SUGGESTIONS, accessToken, {
    method: 'POST',
    body,
    timeoutMs: SUGGEST_TIMEOUT_MS,
  });

export const listSuggestionRepositories = (accessToken: string, connection: string) =>
  agentsRequest<{ repositories: string[] }>(
    `${SUGGESTIONS}/repositories?${new URLSearchParams({ connection })}`,
    accessToken,
    { timeoutMs: SUGGEST_TIMEOUT_MS },
  );
