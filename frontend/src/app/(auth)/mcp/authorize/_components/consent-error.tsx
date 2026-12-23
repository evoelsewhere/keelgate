/** @tier 3 — mcp-authorize-scoped. Shown when the request cannot be offered for consent. */
'use client';

import { Alert } from '@keelgate/hades';
import { AuthShell } from '../../../_components/auth-shell';

export function ConsentError({ title, message }: { title: string; message: string }) {
  return (
    <AuthShell wide title={title}>
      <Alert variant="error">{message}</Alert>
    </AuthShell>
  );
}
