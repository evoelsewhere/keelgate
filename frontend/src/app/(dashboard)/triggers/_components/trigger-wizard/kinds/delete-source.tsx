'use client';

/** @tier 3 — triggers-scoped. Deleting the source chosen on the wizard's source step. */

import { useState } from 'react';
import { Button, ConfirmDialog, Stack, Text } from '@keelgate/hades';
import { ManagedInGitNotice } from '@keelgate/components';
import { removedWithSource } from '../../../_lib/generic-source';
import type { SourceRemoval, TriggerWizardSource } from '../types';

export function DeleteSource({
  source,
  removal,
  onDeleted,
}: {
  source: TriggerWizardSource;
  removal: SourceRemoval;
  onDeleted: () => void;
}) {
  const [open, setOpen] = useState(false);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string | null>(null);

  if (source.integration) {
    return (
      <Text size="caption" color="subtle">
        This source belongs to an integration. To delete it, delete the integration.
      </Text>
    );
  }
  if (source.declared) {
    return <ManagedInGitNotice declared repository={source.repository} />;
  }
  const users = removal.triggersOn(source.id);

  const confirm = async () => {
    setPending(true);
    setError(null);
    const failure = await removal.remove(source.id);
    setPending(false);
    if (failure !== null) {
      setError(failure);
      return;
    }
    setOpen(false);
    onDeleted();
  };

  return (
    <Stack gap="tight" align="start">
      <Button variant="ghost" size="sm" disabled={users.length > 0} onClick={() => setOpen(true)}>
        Delete source
      </Button>
      {users.length > 0 && (
        <Text size="caption" color="subtle">
          Used by {users.join(', ')}. To delete this source, delete{' '}
          {users.length === 1 ? 'that trigger' : 'those triggers'} first.
        </Text>
      )}
      <ConfirmDialog
        open={open}
        title={`Delete source ${source.name}?`}
        description={`Its address stops accepting requests and ${removedWithSource(source.provider, source.config)}. This cannot be undone. Past deliveries stay in the history, but can no longer be replayed.`}
        confirmLabel="Delete source"
        confirming={pending}
        error={error}
        onConfirm={() => void confirm()}
        onClose={() => {
          setOpen(false);
          setError(null);
        }}
      />
    </Stack>
  );
}
