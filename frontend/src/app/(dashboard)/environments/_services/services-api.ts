// Client-side calls to the /api/agents/sandbox-services BFF routes. Never throws.

import { ApiRoute } from '@keelgate/lib/routing/api-routes';
import { writeRequest, type WriteFailure } from '@keelgate/lib/write-request';
import type { TeamService, TeamServiceCheck, TeamServiceRequest } from '@keelgate/shared/api';

const MESSAGES: Record<string, string> = {
  api_authoring_disabled: 'Services in this organization are managed in files.',
  conflict: 'Someone else changed this service. What you typed is kept.',
};

/** Words for the refusals the server states less well; the rest of its messages are shown. */
export const serviceFailure = (failure: WriteFailure) => MESSAGES[failure.code] ?? failure.message;

export const checkService = (body: TeamServiceRequest) =>
  writeRequest<TeamServiceCheck>('POST', ApiRoute.sandboxServices.check(), body);

export const addService = (body: TeamServiceRequest) =>
  writeRequest<TeamService>('POST', ApiRoute.sandboxServices.list(), body);

export const changeService = (name: string, body: TeamServiceRequest) =>
  writeRequest<TeamService>('PATCH', ApiRoute.sandboxServices.detail(name), body);

export const checkServiceAgain = (name: string) =>
  writeRequest<TeamService>('POST', ApiRoute.sandboxServices.recheck(name));

export const removeService = (name: string) =>
  writeRequest<undefined>('DELETE', ApiRoute.sandboxServices.detail(name));
