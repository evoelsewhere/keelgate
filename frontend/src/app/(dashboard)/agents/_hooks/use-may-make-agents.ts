'use client';

import { usePermissions } from '../../_components/permissions-provider';
import { hasScopeCovering } from '@keelgate/lib/permissions';

/** The rights to write agents in one factory. Mirrors Go: policy.FactoryDelegatedWrite and FactoryAutonomousWrite. */
const IN_A_FACTORY = /^factories:[^:]+:agents:(delegated|autonomous):write$/;

/** Whether the person may make an agent, everywhere or in one factory at least. */
export function useMayMakeAgents(): boolean {
  const { scopes, loaded } = usePermissions();
  return (
    loaded &&
    (hasScopeCovering(scopes, 'agents:types:delegated:write') ||
      hasScopeCovering(scopes, 'agents:types:autonomous:write') ||
      scopes.some((s) => IN_A_FACTORY.test(s)))
  );
}
