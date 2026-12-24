'use client';

/** @tier 3 — integrations-scoped. Confirms that the GitHub App posts comments again. */

import { useState } from 'react';
import { ConfirmDialog } from '@keelgate/hades';
import type { Integration } from '@keelgate/shared/api';
import { replaceIntegrationCredentials } from '../_services/integrations-api';

interface RemoveCommentTokenDialogProps {
  name: string;
  /** The account whose token is removed. */
  account: string;
  version: number;
  onClose: () => void;
  onSaved: (integration: Integration) => void;
  /** Someone else changed it: the page reads it again. */
  onStale: () => void;
}

export function RemoveCommentTokenDialog({
  name,
  account,
  version: currentVersion,
  onClose,
  onSaved,
  onStale,
}: RemoveCommentTokenDialogProps) {
  const [version] = useState(currentVersion);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  async function remove() {
    setBusy(true);
    setError(null);
    const res = await replaceIntegrationCredentials(name, { version, remove_comment_token: true });
    if (res.ok) return onSaved(res.data);
    setBusy(false);
    setError(
      res.code === 'conflict'
        ? `${res.message}. Close this window and open it again.`
        : res.message,
    );
    if (res.status === 409) onStale();
  }

  return (
    <ConfirmDialog
      open
      title="Remove comment token"
      description={`The saved token of ${account} is deleted, and the app posts comments again. Delete the token on GitHub too when you no longer need it.`}
      confirmLabel="Remove token"
      confirming={busy}
      error={error}
      onConfirm={() => void remove()}
      onClose={onClose}
    />
  );
}
