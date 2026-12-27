'use client';

/** @tier 3: factories-scoped. The factory from a repository that holds an agent or a trigger, when the person may propose changes to it. */

import { useCallback, useEffect, useState } from 'react';
import type { Factory, FactoryProposal, FactoryRight } from '@keelgate/shared/api';
import { useTenantLocked } from '../../_components/permissions-provider';
import { mayIn } from '../_lib/factory-words';
import { listFactories } from '../_services/factories-api';

export interface ProposalFactory {
  factory: Factory;
  /** The open proposals of the item. */
  open: FactoryProposal[];
  refresh: () => void;
}

/** `id` is null for an item that no repository holds. */
export function useProposalFactory(
  kind: FactoryProposal['kind'],
  id: string | null,
  right: FactoryRight,
): ProposalFactory | null {
  const locked = useTenantLocked();
  const [factories, setFactories] = useState<Factory[]>([]);
  const [reads, setReads] = useState(0);
  useEffect(() => {
    if (id === null) return;
    let open = true;
    void listFactories().then((res) => {
      if (open && res.ok) setFactories(res.data.factories);
    });
    return () => {
      open = false;
    };
  }, [id, reads]);
  const refresh = useCallback(() => setReads((n) => n + 1), []);
  if (id === null || locked) return null;
  for (const factory of factories) {
    const item = factory.import?.items.find((i) => i.kind === kind && i.id === id);
    if (item && mayIn(factory, right)) {
      const open = (factory.proposals ?? []).filter((p) => p.kind === kind && p.name === item.name);
      return { factory, open, refresh };
    }
  }
  return null;
}
