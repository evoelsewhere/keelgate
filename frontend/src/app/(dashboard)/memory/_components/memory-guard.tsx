'use client';

/**
 * @tier 3 · memory-scoped. Who may open the Memory page: a reader of repositories' memories, and
 * whoever may read an agent, for the proposals that wait there.
 */

import type { ReactNode } from 'react';
import { ScopeGuard } from '../../_components/scope-guard';
import { useWaitingProposals } from '../../_components/waiting-proposals';

export const READ_REPOSITORIES = 'agents:memories:read';

export function MemoryGuard({ children }: { children: ReactNode }) {
  const { data, loading } = useWaitingProposals();
  return (
    <ScopeGuard
      scope={READ_REPOSITORIES}
      within="agents:types:read"
      // Whoever made an agent may read it, and no scope of theirs says so.
      open={loading || Boolean(data?.total)}
    >
      {children}
    </ScopeGuard>
  );
}
