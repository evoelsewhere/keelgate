import { describe, expect, it } from 'vitest';
import type { Integration, IntegrationFault } from '@keelgate/shared/api';
import { faultWords } from './fault-words';

const integration = (kind: IntegrationFault['kind'], message: string): Integration =>
  ({
    provider: 'slack',
    repository: 'github.com/example-org/platform-config',
    fault: { kind, reason: 'r', message },
  }) as Integration;

describe('faultWords', () => {
  it('names the secret and the key that are missing, and where to add them', () => {
    expect(
      faultWords(
        integration(
          'needs_setup',
          'Trigger source slack-support is waiting for a signing secret: Secret slack-support has no key signingSecret.',
        ),
      ),
    ).toEqual({
      title: 'Slack triggers cannot start agents yet',
      body: 'The secret slack-support has no key signingSecret. Add it where your secrets are managed, then this clears by itself.',
    });
  });

  it('shows the API’s own sentence when the names cannot be read apart', () => {
    expect(faultWords(integration('needs_setup', 'Waiting for the signing secret.'))?.body).toBe(
      'Waiting for the signing secret.',
    );
  });

  it.each(['out_of_sync', 'invalid_manifest'] as const)('says where %s is fixed', (kind) => {
    expect(faultWords(integration(kind, 'It was refused.'))?.body).toBe(
      'It was refused. Fix it in github.com/example-org/platform-config.',
    );
  });

  it('has nothing to say about an integration that works', () => {
    expect(faultWords({ provider: 'slack' } as Integration)).toBeNull();
  });
});
