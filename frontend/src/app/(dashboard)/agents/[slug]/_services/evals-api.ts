// The browser's writes of an agent's evals through the BFF. Never throws.

import { declarativeRefusal } from '@keelgate/lib/declarative';
import { ApiRoute } from '@keelgate/lib/routing/api-routes';
import { writeRequest, type WriteFailure } from '@keelgate/lib/write-request';
import type {
  AgentType,
  CaseBody,
  EvalCase,
  EvalGate,
  EvalTrial,
  TrialWrite,
  UpdateAgentTypeRequest,
} from '@keelgate/shared/api';

export const addCase = (typeId: string, body: CaseBody & { from_run_id?: string }) =>
  writeRequest<EvalCase>('POST', ApiRoute.agentTypes.evalCases(typeId), body);

export const changeCase = (id: string, body: CaseBody & { revision: number }) =>
  writeRequest<EvalCase>('PUT', ApiRoute.evalCases.detail(id), body);

export const removeCase = (id: string) =>
  writeRequest<undefined>('DELETE', ApiRoute.evalCases.detail(id));

export const prepareCase = (id: string) =>
  writeRequest<EvalCase>('POST', ApiRoute.evalCases.prepare(id));

export const setGate = (typeId: string, gate: EvalGate) =>
  writeRequest<undefined>('PUT', ApiRoute.agentTypes.evalGate(typeId), { gate });

export const beginTrial = (typeId: string, body: TrialWrite) =>
  writeRequest<EvalTrial>('POST', ApiRoute.agentTypes.evalTrials(typeId), body);

export const stopTrial = (id: string) =>
  writeRequest<EvalTrial>('POST', ApiRoute.evalTrials.stop(id));

/** Saves fields of the agent, the changed ones only. */
export const saveVersion = (typeId: string, body: UpdateAgentTypeRequest) =>
  writeRequest<{ data: AgentType }>('PATCH', ApiRoute.agentTypes.detail(typeId), body);

/** The code of an edit that the agent's gate holds back. */
export const UNTRIED = 'untried_version';

/** The refusal's own sentence, without the kind of error the service puts before it. */
export function evalFailure({ code, message }: WriteFailure): string {
  const declared = declarativeRefusal(code);
  if (declared) return declared;
  const rest = message.replace(/^(invalid eval|not now|forbidden): /i, '');
  return rest.charAt(0).toUpperCase() + rest.slice(1);
}
