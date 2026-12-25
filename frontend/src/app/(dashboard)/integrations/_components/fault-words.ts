/** @tier 3 — integrations-scoped. What is wrong with an integration, what stops, and the way out. */
import { PROVIDER_LABEL } from '@keelgate/components';
import type { Integration } from '@keelgate/shared/api';

/** The sentence of the API that names a missing secret and its key. */
const MISSING_KEY = /Secret (\S+) has no key (\S+?)\.?$/;

export function faultWords({
  fault,
  provider,
  repository,
}: Integration): { title: string; body: string } | null {
  if (fault === undefined) return null;
  const inRepository = repository ? `${fault.message} Fix it in ${repository}.` : fault.message;

  switch (fault.kind) {
    case 'needs_setup': {
      const [, secret, key] = MISSING_KEY.exec(fault.message) ?? [];
      return {
        title: `${PROVIDER_LABEL[provider]} triggers cannot start agents yet`,
        body:
          secret && key
            ? `The secret ${secret} has no key ${key}. Add it where your secrets are managed, then this clears by itself.`
            : fault.message,
      };
    }
    case 'out_of_sync':
      return { title: 'Part of this integration was not updated', body: inRepository };
    case 'invalid_manifest':
      return { title: 'The last change to this integration was refused', body: inRepository };
    case 'failing':
    case 'expiring':
      return { title: fault.reason, body: fault.message };
  }
}
