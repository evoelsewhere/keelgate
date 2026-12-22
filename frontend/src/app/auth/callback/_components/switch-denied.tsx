/** @tier 3 — sign-in-callback-scoped. Promote to src/components/ if a second feature needs this. */
'use client';

import { Button, Text } from '@keelgate/hades';
import { AuthShell } from '@keelgate/app/(auth)/_components/auth-shell';

export interface SwitchDeniedProps {
  /** The tenant refused the switch, or its sign-in service did not answer. */
  reason: 'refused' | 'unavailable';
  /** The tenant the person tried to open, when known. */
  tenantName?: string | undefined;
  /** The tenant the session is still in, when known. */
  currentName?: string | undefined;
  /** Returns to the page the switch started from, still in the current tenant. */
  onContinue: () => void;
}

/** Tells the person a tenant switch did not happen and offers the way back. */
export function SwitchDenied({ reason, tenantName, currentName, onContinue }: SwitchDeniedProps) {
  const still = currentName === undefined ? '' : ` You are still signed in to ${currentName}.`;
  const back = currentName === undefined ? 'Back to the console' : `Back to ${currentName}`;
  return (
    <AuthShell
      title={tenantName === undefined ? 'The tenant did not open' : `You cannot open ${tenantName}`}
      description={
        reason === 'refused'
          ? `Your access to it may have been removed.${still}`
          : "Your organisation's sign-in service is not responding. Try again in a few minutes."
      }
    >
      <Button fullWidth title={back} onClick={onContinue}>
        {/* A long tenant name is cut at the end, inside the button. */}
        <Text as="span" truncate style={{ font: 'inherit', color: 'inherit' }}>
          {back}
        </Text>
      </Button>
    </AuthShell>
  );
}
