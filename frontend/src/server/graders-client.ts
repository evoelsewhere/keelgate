/** The Grader write routes of keelgate-agents. Server-side only. */
import 'server-only';

import { agentsRequest } from '@keelgate/server/agents-write';
import { segment } from '@keelgate/server/path-segment';
import type { GraderBody, GraderModel } from '@keelgate/shared/api';

const graders = (typeId: string) => `/api/v1/agent-types/${segment(typeId)}/graders`;

export const listGraderModels = (accessToken: string, typeId: string) =>
  agentsRequest<{ models: GraderModel[] }>(
    `/api/v1/agent-types/${segment(typeId)}/grader-models`,
    accessToken,
  );

export const createGrader = (accessToken: string, typeId: string, body: GraderBody) =>
  agentsRequest<GraderBody>(graders(typeId), accessToken, { method: 'POST', body });

export const replaceGrader = (
  accessToken: string,
  typeId: string,
  name: string,
  body: GraderBody,
) =>
  agentsRequest<GraderBody>(`${graders(typeId)}/${segment(name)}`, accessToken, {
    method: 'PUT',
    body,
  });

export const deleteGrader = (accessToken: string, typeId: string, name: string) =>
  agentsRequest<void>(`${graders(typeId)}/${segment(name)}`, accessToken, { method: 'DELETE' });
