'use client';

import { useHasScope } from '../../_components/permissions-provider';

/**
 * Whether the person may say who has access to the factory. The right to write every agent manages a factory in all else, and
 * gives nobody access to it.
 */
export function useMayGiveRoles(factoryId: string): boolean {
  const here = useHasScope(`factories:${factoryId}:manage`);
  const everywhere = useHasScope('platform:grants:write');
  return here || everywhere;
}
