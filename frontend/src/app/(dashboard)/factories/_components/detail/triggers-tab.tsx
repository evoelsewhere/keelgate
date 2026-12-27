'use client';

/** @tier 3: factories-scoped. The triggers of a factory, with everything the Triggers page does with them. */

import { useMemo } from 'react';
import { EmptyState } from '@keelgate/hades';
import type { Factory } from '@keelgate/shared/api';
import { toAgentTypeRow } from '../../../agents/_types';
import { useHasScopeWithin } from '../../../_components/permissions-provider';
import { TriggerSection } from '../../../triggers/_components/trigger-section';
import type { FactoryParts } from '../../_lib/flow-model';
import { mayIn, memberIds } from '../../_lib/factory-words';

const WORDS = {
  none: 'No triggers yet',
  noneHint: 'Without one a person starts its agents.',
  deleteNote: '',
};

export interface TriggersTabProps {
  factory: Factory;
  parts: FactoryParts;
  /** A trigger came, went or was turned on or off, which the diagram and the state of the factory show too. */
  onChanged: () => void;
}

export function TriggersTab({ factory, parts, onChanged }: TriggersTabProps) {
  const allowed = useHasScopeWithin('triggers:read');
  const ids = useMemo(() => memberIds(factory.triggers), [factory]);
  const agents = useMemo(() => (parts.agents ?? []).map(toAgentTypeRow), [parts.agents]);
  const own = useMemo(() => {
    const members = memberIds(factory.agents);
    return agents.filter((a) => members.has(a.id));
  }, [factory, agents]);
  if (!allowed) {
    return (
      <EmptyState
        icon="zap"
        title="You may not see triggers"
        description="Ask an admin for access to this factory."
      />
    );
  }
  return (
    <TriggerSection
      only={ids}
      hideOrigin={factory.import !== undefined}
      agents={agents}
      // The triggers of a repository's factory are added there.
      {...(!factory.import && {
        createFor: own,
        factoryId: factory.id,
        mayCreate: mayIn(factory, 'triggers:write'),
      })}
      canRunAgent={(id) => agents.some((a) => a.id === id && a.canRun)}
      words={WORDS}
      leaves={(t, target) => {
        const starts = 'routing' in target ? target.routing.candidates : [target.agentTypeId];
        return factory.agents.some((a) => starts.includes(a.id))
          ? null
          : `${t.name} starts no agent of ${factory.name} any more, so it is not listed here.`;
      }}
      onChanged={onChanged}
    />
  );
}
