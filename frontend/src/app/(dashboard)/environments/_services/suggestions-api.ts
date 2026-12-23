// Client-side calls for suggestions from a repository. Never throws.

import { ApiRoute } from '@keelgate/lib/routing/api-routes';
import { writeRequest } from '@keelgate/lib/write-request';
import type {
  ConnectionCatalogEntry,
  EnvironmentSuggestion,
  SuggestionRequest,
} from '@keelgate/shared/api';

export const suggestEnvironment = (body: SuggestionRequest) =>
  writeRequest<EnvironmentSuggestion>('POST', ApiRoute.environmentSuggestions.suggest(), body);

export const readRepositories = (connection: string) =>
  writeRequest<{ repositories: string[] }>(
    'GET',
    ApiRoute.environmentSuggestions.repositories(connection),
  );

/** The GitHub connections of the tenant, none when they cannot be read. */
export async function readGitHubConnections(): Promise<string[]> {
  const res = await writeRequest<{ data?: ConnectionCatalogEntry[] }>(
    'GET',
    ApiRoute.agentTypes.connectors(),
  );
  if (!res.ok) return [];
  return (res.data.data ?? []).filter((c) => c.adapter === 'github_app').map((c) => c.name);
}
