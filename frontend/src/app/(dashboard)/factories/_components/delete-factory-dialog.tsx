'use client';

/** @tier 3: factories-scoped. Deletes a factory of the console. What it holds goes to General, and nothing else is deleted. */

import { useState } from 'react';
import { ConfirmDialog } from '@keelgate/hades';
import type { Factory } from '@keelgate/shared/api';
import { plural } from '@keelgate/utils';
import { deleteFactory } from '../_services/factories-api';

export interface DeleteFactoryDialogProps {
  factory: Factory;
  onClose: () => void;
  onDeleted: () => void;
}

export function DeleteFactoryDialog({ factory, onClose, onDeleted }: DeleteFactoryDialogProps) {
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  const holds = factory.agents.length + factory.triggers.length > 0;

  async function remove() {
    setBusy(true);
    setProblem(null);
    const res = await deleteFactory(factory.id);
    setBusy(false);
    if (!res.ok) return setProblem(res.message);
    onDeleted();
  }

  return (
    <ConfirmDialog
      open
      title="Delete factory"
      description={
        holds
          ? `Delete "${factory.name}"? Its ${plural(factory.agents.length, 'agent', 'agents')} and ${plural(factory.triggers.length, 'trigger', 'triggers')} go to General and work on as before.`
          : `Delete "${factory.name}"? It holds nothing.`
      }
      confirmLabel="Delete factory"
      confirming={busy}
      error={problem}
      onConfirm={() => void remove()}
      onClose={onClose}
    />
  );
}
