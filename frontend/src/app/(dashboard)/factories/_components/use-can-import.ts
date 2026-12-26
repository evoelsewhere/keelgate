'use client';

import { useHasScope, useTenantLocked } from '../../_components/permissions-provider';

/** Whether the person may import and change factories: they may write agents, and the tenant takes writes from the console. */
export function useCanImport(): boolean {
  const delegated = useHasScope('agents:types:delegated:write');
  const autonomous = useHasScope('agents:types:autonomous:write');
  const locked = useTenantLocked();
  return (delegated || autonomous) && !locked;
}
