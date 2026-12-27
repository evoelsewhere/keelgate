/** The routes of the policy service for the people of a factory. Server-side only. */
import 'server-only';

import { serviceRequest } from '@keelgate/server/agents-write';
import { config } from '@keelgate/server/config';
import { segment } from '@keelgate/server/path-segment';
import type { FactoryPeople, FactoryPerson, FactoryRole } from '@keelgate/shared/api';

const people = (id: string) => `${config.policyServiceUrl}/policy/factories/${segment(id)}/people`;

export const listPeople = (accessToken: string, id: string) =>
  serviceRequest<Omit<FactoryPeople, 'names'>>(people(id), accessToken);

export const setRole = (
  accessToken: string,
  id: string,
  principalId: string,
  body: { role?: FactoryRole },
) =>
  serviceRequest<FactoryPerson>(`${people(id)}/${segment(principalId)}`, accessToken, {
    method: 'PUT',
    body,
  });

export const removeRole = (accessToken: string, id: string, principalId: string) =>
  serviceRequest<void>(`${people(id)}/${segment(principalId)}`, accessToken, { method: 'DELETE' });
