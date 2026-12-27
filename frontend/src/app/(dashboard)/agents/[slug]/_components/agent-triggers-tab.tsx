'use client';

/**
 * @tier 3 — agents/[slug]-scoped. The triggers that start THIS agent. This file owns the scoping and nothing else: the list,
 * the dialogs and every action are the Triggers feature's own.
 */

import { useEffect, useState } from 'react';
import { EmptyState } from '@keelgate/hades';
import { TriggerSection } from '../../../triggers/_components/trigger-section';
import type { TargetPatch, TriggerRow } from '../../../triggers/_types';
import { useAgentDetailContext } from '../_context/agent-detail-context';
import { fetchAgentTypes } from '../../_services/agents-api';
import type { AgentTypeRow } from '../../_types';

const WORDS = {
  none: 'No triggers for this agent',
  noneHint:
    'Create a trigger to run this agent automatically from a webhook event, a schedule, or a manual fire.',
  deleteNote: ' for this agent',
};

function startsAgent(target: TargetPatch, agentId: string): boolean {
  return 'routing' in target
    ? target.routing.candidates.includes(agentId)
    : target.agentTypeId === agentId;
}

export interface AgentTriggersTabProps {
  /** The caller may make triggers in the agent's factory, though not everywhere. */
  mayCreate?: boolean;
}

export function AgentTriggersTab({ mayCreate = false }: AgentTriggersTabProps) {
  const { agent } = useAgentDetailContext();
  // Every tenant agent, so a routed trigger's other candidates show by name.
  const [tenantAgents, setTenantAgents] = useState<AgentTypeRow[]>([]);
  const agentId = agent?.id ?? '';
  useEffect(() => {
    if (!agentId) return;
    void fetchAgentTypes().then((types) => setTenantAgents(types.data));
  }, [agentId]);

  if (!agent) return null;

  // Delegated agents cannot be bound to automated sources at all — explain the
  // constraint here instead of offering a form that would be refused on submit.
  if (agent.identityMode === 'delegated') {
    return (
      <EmptyState
        icon="user-check"
        title="Delegated agents cannot be triggered"
        description="This agent acts on behalf of the person who runs it, so only a person can start it. Triggers and other automated sources cannot be bound to it. To automate this work, create an autonomous agent instead."
      />
    );
  }

  return (
    <TriggerSection
      agentTypeId={agent.id}
      // This agent still names itself when the tenant list failed to load.
      agents={tenantAgents.length > 0 ? tenantAgents : [agent]}
      canRunAgent={(id) =>
        id === agent.id ? agent.canRun : tenantAgents.some((a) => a.id === id && a.canRun)
      }
      createFor={[
        {
          id: agent.id,
          slug: agent.slug,
          name: agent.name,
          identityMode: agent.identityMode,
          canRun: agent.canRun,
        },
      ]}
      mayCreate={mayCreate}
      words={WORDS}
      leaves={(t: TriggerRow, target: TargetPatch) =>
        startsAgent(target, agent.id) ? null : `${t.name} no longer starts this agent.`
      }
    />
  );
}
