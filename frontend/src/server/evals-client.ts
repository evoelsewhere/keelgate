/** The eval routes of keelgate-agents. Server-side only. */
import 'server-only';

import { agentsRequest } from '@keelgate/server/agents-write';
import { segment } from '@keelgate/server/path-segment';
import type {
  CaseBody,
  EvalCase,
  EvalGate,
  EvalsResponse,
  EvalTrial,
  TrialWrite,
} from '@keelgate/shared/api';

const evals = (typeId: string) => `/api/v1/agent-types/${segment(typeId)}/evals`;
const evalCase = (id: string) => `/api/v1/eval-cases/${segment(id)}`;
const trial = (id: string) => `/api/v1/eval-trials/${segment(id)}`;

export const readEvals = (accessToken: string, typeId: string) =>
  agentsRequest<EvalsResponse>(evals(typeId), accessToken);

export const setEvalGate = (accessToken: string, typeId: string, body: { gate: EvalGate }) =>
  agentsRequest<void>(`${evals(typeId)}/gate`, accessToken, { method: 'PUT', body });

export const createCase = (
  accessToken: string,
  typeId: string,
  body: CaseBody & { from_run_id?: string },
) => agentsRequest<EvalCase>(`${evals(typeId)}/cases`, accessToken, { method: 'POST', body });

export const changeCase = (
  accessToken: string,
  id: string,
  body: CaseBody & { revision: number },
) => agentsRequest<EvalCase>(evalCase(id), accessToken, { method: 'PUT', body });

export const removeCase = (accessToken: string, id: string) =>
  agentsRequest<void>(evalCase(id), accessToken, { method: 'DELETE' });

export const prepareCase = (accessToken: string, id: string) =>
  agentsRequest<EvalCase>(`${evalCase(id)}/prepare`, accessToken, { method: 'POST' });

export const beginTrial = (accessToken: string, typeId: string, body: TrialWrite) =>
  agentsRequest<EvalTrial>(`${evals(typeId)}/trials`, accessToken, { method: 'POST', body });

export const readTrial = (accessToken: string, id: string) =>
  agentsRequest<EvalTrial>(trial(id), accessToken);

export const stopTrial = (accessToken: string, id: string) =>
  agentsRequest<EvalTrial>(`${trial(id)}/stop`, accessToken, { method: 'POST' });
