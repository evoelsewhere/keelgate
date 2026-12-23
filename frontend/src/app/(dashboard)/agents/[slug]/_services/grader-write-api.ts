// The browser's writes of an agent's Graders through the BFF. Never throws.

import { ApiRoute } from '@keelgate/lib/routing/api-routes';
import { writeRequest, type WriteFailure } from '@keelgate/lib/write-request';
import type { GraderBody, GraderModel, GraderProblem } from '@keelgate/shared/api';

const MESSAGES: Record<string, string> = {
  api_authoring_disabled: 'Graders in this organization are managed in files.',
  managed_by_resource: 'A Grader declared in a file holds this.',
  conflict: 'Someone else changed this Grader. What you typed is kept.',
};

export const graderFailure = (failure: WriteFailure) => MESSAGES[failure.code] ?? failure.message;

/** The rules state a problem as the rest of a sentence about its field. */
const asSentence = (p: GraderProblem): GraderProblem => ({
  ...p,
  message:
    p.message === 'is required'
      ? 'Required.'
      : p.message.charAt(0).toUpperCase() + p.message.slice(1),
});

/** The rules a refused body breaks, or none when the refusal is of another kind. */
export function graderProblems(failure: WriteFailure): GraderProblem[] {
  if (failure.code === 'invalid_grader' && Array.isArray(failure.details.errors))
    return (failure.details.errors as GraderProblem[]).map(asSentence);
  const { field } = failure.details;
  return typeof field === 'string' ? [{ question: null, field, message: failure.message }] : [];
}

export const readGraderModels = (typeId: string) =>
  writeRequest<{ models: GraderModel[] }>('GET', ApiRoute.agentTypes.graderModels(typeId));

export const addGrader = (typeId: string, body: GraderBody) =>
  writeRequest<GraderBody>('POST', ApiRoute.agentTypes.graders(typeId), body);

export const changeGrader = (typeId: string, name: string, body: GraderBody) =>
  writeRequest<GraderBody>('PUT', ApiRoute.agentTypes.grader(typeId, name), body);

export const removeGrader = (typeId: string, name: string) =>
  writeRequest<undefined>('DELETE', ApiRoute.agentTypes.grader(typeId, name));
