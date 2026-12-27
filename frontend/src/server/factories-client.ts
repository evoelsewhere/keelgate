/** The routes of keelgate-agents for factories. Server-side only. */
import 'server-only';

import { agentsRequest } from '@keelgate/server/agents-write';
import { segment } from '@keelgate/server/path-segment';
import type { Factory, FactoryActivity } from '@keelgate/shared/api';

const FACTORIES = '/api/v1/factories';

export const listFactories = (accessToken: string) =>
  agentsRequest<{ factories: Factory[] }>(FACTORIES, accessToken);

export const getFactory = (accessToken: string, id: string) =>
  agentsRequest<Factory>(`${FACTORIES}/${segment(id)}`, accessToken);

export const getActivity = (accessToken: string, id: string) =>
  agentsRequest<FactoryActivity>(`${FACTORIES}/${segment(id)}/activity`, accessToken);
