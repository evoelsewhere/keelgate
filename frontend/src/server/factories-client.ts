/** The routes of keelgate-agents for factories. Server-side only. */
import 'server-only';

import { config } from '@keelgate/server/config';
import { ApiError } from '@keelgate/server/api-error';
import { agentsRequest } from '@keelgate/server/agents-write';
import { segment } from '@keelgate/server/path-segment';
import type {
  Factory,
  FactoryActivity,
  FactoryExport,
  FactoryExportRequest,
  FactoryFiles,
  FactoryLimit,
  FactoryLimitState,
  FactoryProposal,
  FactoryProposalRequest,
  FactoryWrite,
} from '@keelgate/shared/api';

const FACTORIES = '/api/v1/factories';

export const listFactories = (accessToken: string) =>
  agentsRequest<{ factories: Factory[] }>(FACTORIES, accessToken);

export const getFactory = (accessToken: string, id: string) =>
  agentsRequest<Factory>(`${FACTORIES}/${segment(id)}`, accessToken);

export const getActivity = (accessToken: string, id: string) =>
  agentsRequest<FactoryActivity>(`${FACTORIES}/${segment(id)}/activity`, accessToken);

export const createFactory = (accessToken: string, body: FactoryWrite) =>
  agentsRequest<Factory>(FACTORIES, accessToken, { method: 'POST', body });

export const updateFactory = (accessToken: string, id: string, body: Partial<FactoryWrite>) =>
  agentsRequest<Factory>(`${FACTORIES}/${segment(id)}`, accessToken, { method: 'PATCH', body });

/** With `release` its agents go to General. Without it a factory that holds any is not deleted. */
export const deleteFactory = (accessToken: string, id: string, release: boolean) =>
  agentsRequest<void>(
    `${FACTORIES}/${segment(id)}${release ? '?agents=general' : ''}`,
    accessToken,
    { method: 'DELETE' },
  );

export const getLimit = (accessToken: string, id: string) =>
  agentsRequest<FactoryLimitState>(`${FACTORIES}/${segment(id)}/limit`, accessToken);

/** A limit that stops agents is a 409 that names them, until `stop_agents` agrees. */
export const setLimit = (
  accessToken: string,
  id: string,
  body: { limit: FactoryLimit | null; stop_agents?: boolean },
) =>
  agentsRequest<FactoryLimitState>(`${FACTORIES}/${segment(id)}/limit`, accessToken, {
    method: 'PUT',
    body,
  });

/** Opening a pull request reads the repository first. */
const EXPORT_TIMEOUT_MS = 120_000;

/** The files of the pull request, without what another repository holds. */
export const getFiles = (accessToken: string, id: string) =>
  agentsRequest<FactoryFiles>(`${FACTORIES}/${segment(id)}/export?for=repository`, accessToken);

export const openExport = (accessToken: string, id: string, body: FactoryExportRequest) =>
  agentsRequest<FactoryExport>(`${FACTORIES}/${segment(id)}/export`, accessToken, {
    method: 'POST',
    body,
    timeoutMs: EXPORT_TIMEOUT_MS,
  });

export const cancelExport = (accessToken: string, id: string) =>
  agentsRequest<void>(`${FACTORIES}/${segment(id)}/export`, accessToken, { method: 'DELETE' });

/** The files as a ZIP, unread. */
export async function getArchive(accessToken: string, id: string): Promise<Response> {
  const response = await fetch(
    `${config.keelgateAgentsUrl}${FACTORIES}/${segment(id)}/export/archive`,
    {
      headers: { Authorization: `Bearer ${accessToken}` },
      cache: 'no-store',
      signal: AbortSignal.timeout(EXPORT_TIMEOUT_MS),
    },
  );
  if (response.ok) return response;
  const err = (await response.json().catch(() => ({}))) as { code?: string; message?: string };
  throw new ApiError(response.status, err.code ?? 'UNKNOWN', err.message ?? response.statusText);
}

/** A file that moved on in the branch is a 409 with the reason `file_moved`, until `on_top` agrees. */
export const proposeChange = (accessToken: string, id: string, body: FactoryProposalRequest) =>
  agentsRequest<FactoryProposal>(`${FACTORIES}/${segment(id)}/proposals`, accessToken, {
    method: 'POST',
    body,
    timeoutMs: EXPORT_TIMEOUT_MS,
  });
