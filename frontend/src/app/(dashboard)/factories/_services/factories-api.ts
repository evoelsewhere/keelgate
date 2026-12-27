// Client-side calls for factories and for the repositories that hold them. Never throws.

import { ApiRoute } from '@keelgate/lib/routing/api-routes';
import { writeRequest } from '@keelgate/lib/write-request';
import type {
  Factory,
  FactoryActivity,
  FactoryExport,
  FactoryExportRequest,
  FactoryFiles,
  FactoryLimit,
  FactoryLimitState,
  FactoryPeople,
  FactoryProposal,
  FactoryProposalRequest,
  FactoryPerson,
  FactoryRole,
  FactoryWrite,
  RepositoryBranches,
  RepositoryImport,
  RepositoryImportPreview,
  RepositoryImportRequest,
} from '@keelgate/shared/api';

export const listFactories = () =>
  writeRequest<{ factories: Factory[] }>('GET', ApiRoute.factories.list());

export const readFactory = (id: string) =>
  writeRequest<Factory>('GET', ApiRoute.factories.detail(id));

export const createFactory = (body: FactoryWrite) =>
  writeRequest<Factory>('POST', ApiRoute.factories.list(), body);

export const updateFactory = (id: string, body: Partial<FactoryWrite>) =>
  writeRequest<Factory>('PATCH', ApiRoute.factories.detail(id), body);

/** Its agents go to General. */
export const deleteFactory = (id: string) =>
  writeRequest<void>('DELETE', `${ApiRoute.factories.detail(id)}?agents=general`);

export const readActivity = (id: string) =>
  writeRequest<FactoryActivity>('GET', ApiRoute.factories.activity(id));

export const readLimit = (id: string) =>
  writeRequest<FactoryLimitState>('GET', ApiRoute.factories.limit(id));

/** With `stop` the agents over the limit start no run until they are changed. */
export const saveLimit = (id: string, limit: FactoryLimit | null, stop = false) =>
  writeRequest<FactoryLimitState>('PUT', ApiRoute.factories.limit(id), {
    limit,
    ...(stop && { stop_agents: true }),
  });

/** The files of a pull request, and what they leave out. */
export const readFiles = (id: string) =>
  writeRequest<FactoryFiles>('GET', ApiRoute.factories.export(id));

export const openExport = (id: string, body: FactoryExportRequest) =>
  writeRequest<FactoryExport>('POST', ApiRoute.factories.export(id), body);

/** The files as a ZIP, or why there are none. */
export async function readArchive(id: string): Promise<{ zip: Blob } | { error: string }> {
  try {
    const res = await fetch(ApiRoute.factories.archive(id), { cache: 'no-store' });
    if (res.ok) return { zip: await res.blob() };
    const body = (await res.json().catch(() => null)) as { message?: string } | null;
    return { error: body?.message || `The download failed (${res.status}). Try again.` };
  } catch {
    return { error: 'The server was not reached. Try again.' };
  }
}

/** The pull request stays open on GitHub. */
export const cancelExport = (id: string) =>
  writeRequest<void>('DELETE', ApiRoute.factories.export(id));

export const proposeChange = (id: string, body: FactoryProposalRequest) =>
  writeRequest<FactoryProposal>('POST', ApiRoute.factories.proposals(id), body);

export const readPeople = (id: string) =>
  writeRequest<FactoryPeople>('GET', ApiRoute.factories.people(id));

export const setRole = (id: string, principalId: string, role: FactoryRole) =>
  writeRequest<FactoryPerson>('PUT', ApiRoute.factories.person(id, principalId), { role });

export const removeRole = (id: string, principalId: string) =>
  writeRequest<void>('DELETE', ApiRoute.factories.person(id, principalId));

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
