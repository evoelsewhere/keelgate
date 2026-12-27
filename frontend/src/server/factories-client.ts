/** The routes of keelgate-agents for factories. Server-side only. */
import 'server-only';

import { agentsRequest } from '@keelgate/server/agents-write';
import { segment } from '@keelgate/server/path-segment';
import type {
  Factory,
  FactoryActivity,
  FactoryLimit,
  FactoryLimitState,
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
