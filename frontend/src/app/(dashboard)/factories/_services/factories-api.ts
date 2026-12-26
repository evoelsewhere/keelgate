// Client-side calls for factories, which the API calls imports from a repository. Never throws.

import { ApiRoute } from '@keelgate/lib/routing/api-routes';
import { writeRequest } from '@keelgate/lib/write-request';
import type {
  FactoryActivity,
  RepositoryBranches,
  RepositoryImport,
  RepositoryImportPreview,
  RepositoryImportRequest,
} from '@keelgate/shared/api';

export const listImports = () =>
  writeRequest<{ imports: RepositoryImport[] }>('GET', ApiRoute.repositoryImports.list());

export const readImport = (id: string) =>
  writeRequest<RepositoryImport>('GET', ApiRoute.repositoryImports.detail(id));

export const readActivity = (id: string) =>
  writeRequest<FactoryActivity>('GET', ApiRoute.repositoryImports.activity(id));

export const readBranches = (connection: string, repository: string) =>
  writeRequest<RepositoryBranches>(
    'GET',
    ApiRoute.repositoryImports.branches(connection, repository),
  );

export const previewImport = (body: RepositoryImportRequest) =>
  writeRequest<RepositoryImportPreview>('POST', ApiRoute.repositoryImports.preview(), body);

export const createImport = (body: RepositoryImportRequest) =>
  writeRequest<RepositoryImport>('POST', ApiRoute.repositoryImports.list(), body);

export const followImport = (id: string, follow: boolean) =>
  writeRequest<RepositoryImport>('PATCH', ApiRoute.repositoryImports.detail(id), { follow });

/** takeOver names the items of the console that the repository's take the place of. */
export const applyImport = (id: string, takeOver: string[] = []) =>
  writeRequest<RepositoryImport>('POST', ApiRoute.repositoryImports.apply(id), {
    take_over: takeOver,
  });

export const disconnectImport = (id: string) =>
  writeRequest<void>('DELETE', ApiRoute.repositoryImports.detail(id));
