'use client';

/** @tier 3: factories-scoped. The triggers of a factory, with everything the Triggers page does with them. */

import { useMemo } from 'react';
import { EmptyState } from '@keelgate/hades';
import type { RepositoryImport } from '@keelgate/shared/api';
import { toAgentTypeRow } from '../../../agents/_types';
import { useHasScope } from '../../../_components/permissions-provider';
import { TriggerSection } from '../../../triggers/_components/trigger-section';
import type { FactoryParts } from '../../_lib/flow-model';
import { appliedIds } from '../../_lib/repository-import';

const WORDS = {
  none: 'No triggers yet',
  noneHint: 'The repository has brought none that was applied, so a person starts its agents.',
  deleteNote: '',
};

export interface TriggersTabProps {
  factory: RepositoryImport;
  parts: FactoryParts;
  /** A trigger was turned on or off, which the diagram and the state of the factory show too. */
  onChanged: () => void;
}

export function TriggersTab({ factory, parts, onChanged }: TriggersTabProps) {
  const allowed = useHasScope('triggers:read');
  const ids = useMemo(() => appliedIds(factory, 'triggers'), [factory]);
  const agents = useMemo(() => (parts.agents ?? []).map(toAgentTypeRow), [parts.agents]);
  if (!allowed) {
    return (
      <EmptyState
        icon="zap"
        title="You may not see triggers"
        description="Ask an admin for the scope triggers:read."
      />
    );
  }
  return (
    <TriggerSection
      only={ids}
      agents={agents}
      canRunAgent={(id) => agents.some((a) => a.id === id && a.canRun)}
      words={WORDS}
      onChanged={onChanged}
    />
  );
}
