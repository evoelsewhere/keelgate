'use client';

/**
 * @tier 3 — triggers-owned, used by the Triggers page and the agent page's Triggers tab. Confirms
 * deleting a trigger, and offers to delete a generic source that no other trigger uses.
 */

import { useEffect, useState } from 'react';
import { Checkbox, ConfirmDialog, Stack, Text } from '@keelgate/hades';
import { listTriggers } from '../_services/triggers-api';
import { takesVerification } from '../_lib/alert-source';
import { removedWithSource } from '../_lib/generic-source';
import type { SourceRow, TriggerRow } from '../_types';
import { useHasScope, useTenantLocked } from '../../_components/permissions-provider';

interface DeleteTriggerDialogProps {
  /** The trigger awaiting confirmation; null keeps the dialog closed. */
  trigger: TriggerRow | null;
  sources: SourceRow[];
  description: string;
  confirming: boolean;
  error: string | null;
  /** Called with the source to delete as well, when the person asked for that. */
  onConfirm: (source?: SourceRow) => void;
  onClose: () => void;
}

export function DeleteTriggerDialog(props: DeleteTriggerDialogProps) {
  // Keyed on the trigger, so a tick never carries over to the next one.
  return props.trigger === null ? null : (
    <Dialog key={props.trigger.id} {...props} trigger={props.trigger} />
  );
}

function Dialog({
  trigger,
  sources,
  description,
  confirming,
  error,
  onConfirm,
  onClose,
}: DeleteTriggerDialogProps & { trigger: TriggerRow }) {
  const canWrite = useHasScope('triggers:write');
  const locked = useTenantLocked();
  const source = sources.find((s) => s.id === trigger.sourceId);
  // A declared source is deleted in git, and an integration's source with its integration.
  const removable =
    canWrite &&
    !locked &&
    source !== undefined &&
    takesVerification(source.provider) &&
    !source.declared &&
    !source.integration;
  const [unused, setUnused] = useState(false);
  // Off until asked for: a new source has a new address and secret, so the sender
  // would have to be set up again.
  const [alsoSource, setAlsoSource] = useState(false);

  useEffect(() => {
    if (!removable) return;
    let mounted = true;
    void listTriggers().then((res) => {
      if (!mounted || res.error !== null) return;
      setUnused(!res.triggers.some((t) => t.source_id === trigger.sourceId && t.id !== trigger.id));
    });
    return () => {
      mounted = false;
    };
  }, [removable, trigger.id, trigger.sourceId]);

  return (
    <ConfirmDialog
      open
      title="Delete trigger"
      description={description}
      confirmLabel={alsoSource ? 'Delete trigger and source' : 'Delete trigger'}
      confirming={confirming}
      error={error}
      onConfirm={() => onConfirm(alsoSource ? source : undefined)}
      onClose={onClose}
    >
      {unused && source !== undefined && (
        <Stack gap="tight">
          <Checkbox checked={alsoSource} onChange={setAlsoSource} disabled={confirming}>
            <Text as="span" size="supporting">
              Also delete the source {source.name}
            </Text>
          </Checkbox>
          <Text size="caption" color="muted">
            No other trigger uses it. Deleting it removes its address, and{' '}
            {removedWithSource(source.provider, source.config)} for good. Keep it if you plan to use
            it again.
          </Text>
        </Stack>
      )}
    </ConfirmDialog>
  );
}
