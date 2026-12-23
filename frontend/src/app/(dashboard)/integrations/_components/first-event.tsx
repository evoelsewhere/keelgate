'use client';

/**
 * @tier 3 — integrations-scoped. Whether events arrive: waiting for the first one, with the address
 * to set in the provider, then the last one, or why the last delivery was refused.
 */

import { Anchor, Button, CopyField, Skeleton, Stack, StatusDot, Text } from '@keelgate/hades';
import { PROVIDER_LABEL, TimeAgo } from '@keelgate/components';
import { useApiHost } from '@keelgate/lib/api-host';
import type { Integration, WebhookSource } from '@keelgate/shared/api';
import { deliveryState, useWebhookSource } from '../_hooks/use-webhook-source';

const DOTS = { waiting: 'pending', received: 'healthy', refused: 'error' } as const;

function Words({ source }: { source: WebhookSource | null }) {
  const state = deliveryState(source);
  if (state === 'refused' && source?.last_rejection_at) {
    return (
      <Text size="supporting" style={{ overflowWrap: 'anywhere' }}>
        The last delivery was refused <TimeAgo at={source.last_rejection_at} />
        {source.last_rejection_reason && `: ${source.last_rejection_reason}`}
      </Text>
    );
  }
  if (state === 'received') {
    return (
      <Text size="supporting">
        {source?.last_accepted_at ? (
          <>
            Last event received <TimeAgo at={source.last_accepted_at} />
          </>
        ) : (
          'Events have been received'
        )}
      </Text>
    );
  }
  return <Text size="supporting">Waiting for the first event</Text>;
}

export function FirstEvent({ integration }: { integration: Integration }) {
  const label = PROVIDER_LABEL[integration.provider];
  // The integration's source has the id that ends its webhook address.
  const { load, check } = useWebhookSource(integration.webhook_path.split('/').pop() ?? '');
  const host = useApiHost();

  if (load.status === 'loading') return <Skeleton shape="line" width="half" size="xs" />;

  const source = load.status === 'ready' ? load.source : null;
  const state = deliveryState(source);
  const received = load.status === 'ready' && state === 'received';

  return (
    <Stack gap="snug" data-slot="first-event" minWidth="none">
      <Stack direction="horizontal" align="center" gap="snug" wrap>
        {load.status === 'error' ? (
          <Text size="supporting" color="muted">
            {load.code === 403
              ? 'You cannot see whether events arrive: that needs permission to read triggers.'
              : 'Whether events arrive could not be read.'}
          </Text>
        ) : (
          // One item, so the row never wraps between the dot and its sentence.
          <Stack direction="horizontal" align="center" gap="snug" minWidth="none">
            <StatusDot status={DOTS[state]} size="sm" aria-hidden />
            <Words source={source} />
          </Stack>
        )}
        {!received && !(load.status === 'error' && load.code === 403) && (
          <Button variant="ghost" size="sm" onClick={check}>
            Check again
          </Button>
        )}
      </Stack>
      {!received && host && (
        <Stack gap="tight" minWidth="none" maxWidth="prose">
          {integration.provider === 'slack' ? (
            <Text size="supporting" color="muted">
              Verify the address in Slack: open{' '}
              <Anchor href="https://api.slack.com/apps" target="_blank" rel="noopener noreferrer">
                your app
              </Anchor>
              , then Event Subscriptions, and select Retry beside this request URL.
            </Text>
          ) : (
            <Text size="supporting" color="muted">
              {label} sends events to this address.
            </Text>
          )}
          <CopyField
            label="Webhook URL"
            value={`https://${host}${integration.webhook_path}`}
            mono
            wrap
          />
        </Stack>
      )}
    </Stack>
  );
}
