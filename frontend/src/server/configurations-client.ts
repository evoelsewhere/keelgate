/** The routes of keelgate-agents for the versions of an agent. Server-side only. */
import 'server-only';

import { agentsRequest } from '@keelgate/server/agents-write';
import { segment } from '@keelgate/server/path-segment';
import type {
  AgentConfigurationsResponse,
  RestoredConfiguration,
  RunConfiguration,
} from '@keelgate/shared/api';

const configurations = (typeId: string) => `/api/v1/agent-types/${segment(typeId)}/configurations`;

export const listConfigurations = (accessToken: string, typeId: string) =>
  agentsRequest<AgentConfigurationsResponse>(configurations(typeId), accessToken);

export const restoreConfiguration = (accessToken: string, typeId: string, digest: string) =>
  agentsRequest<RestoredConfiguration>(
    `${configurations(typeId)}/${segment(digest)}/restore`,
    accessToken,
    { method: 'POST' },
  );

export const runConfiguration = (accessToken: string, runId: string) =>
  agentsRequest<RunConfiguration>(`/api/v1/runs/${segment(runId)}/configuration`, accessToken);
