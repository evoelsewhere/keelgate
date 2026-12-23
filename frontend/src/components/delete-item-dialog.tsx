'use client';

/** @tier 2 — keelgate-domain-aware: console items and the agents that use them. Used by: connections, mcp-gateway, policy. */

import { useState } from 'react';
import Link from 'next/link';
import { Anchor, ConfirmDialog, Stack, Text } from '@keelgate/hades';
import { deleteItem, type ItemFailure } from '@keelgate/lib/console-items-api';
import { APP_ROUTES } from '@keelgate/lib/routing';
import type { ConsoleItemKind } from '@keelgate/lib/routing/api-routes';

export interface DeleteItemDialogProps {
  kind: ConsoleItemKind;
  name: string;
  title: string;
  /** What deleting it takes away. */
  description: string;
  onClose: () => void;
  onDeleted: () => void;
}

/** Confirms a delete. A refusal because agents use the item names them. */
export function DeleteItemDialog({
  kind,
  name,
  title,
  description,
  onClose,
  onDeleted,
}: DeleteItemDialogProps) {
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState<ItemFailure | null>(null);

  const inUse = failure?.code === 'in_use';

  async function remove() {
    setBusy(true);
    setFailure(null);
    const res = await deleteItem(kind, name);
    if (res.ok) return onDeleted();
    setBusy(false);
    setFailure(res);
  }

  return (
    <ConfirmDialog
      open
      title={title}
      description={description}
      confirmLabel="Delete"
      confirming={busy}
      error={inUse ? null : (failure?.message ?? null)}
      onConfirm={() => void remove()}
      onClose={onClose}
    >
      {inUse && (
        <Stack gap="tight" align="start" role="alert">
          <Text size="supporting" weight="emphasis">
            {failure.message}
          </Text>
          {failure.agents.map((agent) => (
            <Anchor key={agent.id} asChild size="sm">
              <Link href={APP_ROUTES.agents.detail(agent.slug)}>{agent.name}</Link>
            </Anchor>
          ))}
          {failure.others > 0 && (
            <Text size="supporting" color="muted">
              {failure.agents.length > 0 ? 'And ' : ''}
              {failure.others} {failure.others === 1 ? 'agent' : 'agents'} that you cannot see.
            </Text>
          )}
        </Stack>
      )}
    </ConfirmDialog>
  );
}
