/** The routes of keelgate-agents for imports from a repository. Server-side only. */
import 'server-only';

import { agentsRequest } from '@keelgate/server/agents-write';
import { segment } from '@keelgate/server/path-segment';
import type {
  FactoryActivity,
  RepositoryBranches,
  RepositoryImport,
  RepositoryImportPreview,
  RepositoryImportRequest,
} from '@keelgate/shared/api';

/** The repository is downloaded and read, and an apply then waits for items that need another one. */
const TIMEOUT_MS = 120_000;

const IMPORTS = '/api/v1/repository-imports';

const write = <T>(accessToken: string, path: string, method: string, body?: unknown) =>
  agentsRequest<T>(path, accessToken, { method, body, timeoutMs: TIMEOUT_MS });

export const listImports = (accessToken: string) =>
  agentsRequest<{ imports: RepositoryImport[] }>(IMPORTS, accessToken);

export const getImport = (accessToken: string, id: string) =>
  agentsRequest<RepositoryImport>(`${IMPORTS}/${segment(id)}`, accessToken);

export const getActivity = (accessToken: string, id: string) =>
  agentsRequest<FactoryActivity>(`${IMPORTS}/${segment(id)}/activity`, accessToken);

export const listBranches = (accessToken: string, connection: string, repository: string) =>
  write<RepositoryBranches>(
    accessToken,
    `${IMPORTS}/branches?${new URLSearchParams({ connection, repository })}`,
    'GET',
  );

export const previewImport = (accessToken: string, body: RepositoryImportRequest) =>
  write<RepositoryImportPreview>(accessToken, `${IMPORTS}/preview`, 'POST', body);

export const createImport = (accessToken: string, body: RepositoryImportRequest) =>
  write<RepositoryImport>(accessToken, IMPORTS, 'POST', body);

export const followImport = (accessToken: string, id: string, body: { follow?: boolean }) =>
  write<RepositoryImport>(accessToken, `${IMPORTS}/${segment(id)}`, 'PATCH', body);

export const applyImport = (accessToken: string, id: string, body: { take_over?: string[] }) =>
  write<RepositoryImport>(accessToken, `${IMPORTS}/${segment(id)}/apply`, 'POST', body);

export const disconnectImport = (accessToken: string, id: string) =>
  write<void>(accessToken, `${IMPORTS}/${segment(id)}`, 'DELETE');
