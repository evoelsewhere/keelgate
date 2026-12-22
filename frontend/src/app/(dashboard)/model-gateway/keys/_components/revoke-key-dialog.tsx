/** @tier 3 — keys-scoped. Asks before a key is revoked. */
import { ConfirmDialog } from '@keelgate/hades';

export interface RevokeKeyDialogProps {
  /** The key being revoked; null closes the dialog. */
  name: string | null;
  revoking: boolean;
  error: string | null;
  onConfirm: () => void;
  onClose: () => void;
}

export function RevokeKeyDialog({
  name,
  revoking,
  error,
  onConfirm,
  onClose,
}: RevokeKeyDialogProps) {
  return (
    <ConfirmDialog
      open={name !== null}
      title={`Revoke ${name ?? 'key'}?`}
      description="Tools and scripts that use this key stop working at once. This cannot be undone."
      confirmLabel="Revoke key"
      confirming={revoking}
      error={error}
      onConfirm={onConfirm}
      onClose={onClose}
    />
  );
}
