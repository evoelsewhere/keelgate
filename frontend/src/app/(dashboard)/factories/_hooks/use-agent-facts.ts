'use client';

/** @tier 3: factories-scoped. What the list of agents leaves out of one agent: its budget, and the names of its environments. */

import { useEffect, useState } from 'react';
import type { AgentBudget, AgentType } from '@keelgate/shared/api';
import { ApiRoute } from '@keelgate/lib/routing/api-routes';
import { useHasScope } from '../../_components/permissions-provider';
import { fetchEnvironments, fetchRead } from '../../agents/_services/agents-api';

export interface AgentFacts {
  /** Undefined while it is read, null when the answer names none: it has none, or it could not be told. */
  budget: AgentBudget | null | undefined;
  /** By id. Null while they are read, or when the viewer may not read them. */
  environments: ReadonlyMap<string, string> | null;
}

export function useAgentFacts(id: string): AgentFacts {
  const [budget, setBudget] = useState<AgentFacts['budget']>();
  const [environments, setEnvironments] = useState<AgentFacts['environments']>(null);
  const named = useHasScope('agents:environments:read');
  useEffect(() => {
    let open = true;
    void fetchRead<{ data: AgentType }>(ApiRoute.agentTypes.detail(id)).then(({ data }) => {
      if (open) setBudget(data?.data.budget ?? null);
    });
    return () => {
      open = false;
    };
  }, [id]);
  useEffect(() => {
    if (!named) return;
    let open = true;
    void fetchEnvironments().then(({ data, error }) => {
      if (open && error === null) setEnvironments(new Map(data.map((e) => [e.id, e.name])));
    });
    return () => {
      open = false;
    };
  }, [named]);
  return { budget, environments };
}
