'use client';

/** @tier 3 — integrations-scoped. Confirms removing a console integration and says what uses it. */

import { useEffect, useState } from 'react';
import { Anchor, ConfirmDialog, Stack, Text } from '@keelgate/hades';
import { PROVIDER_LABEL } from '@keelgate/components';
import type { Integration } from '@keelgate/shared/api';
import { isFormProvider, PROVIDER_GUIDES, withoutEvents } from '../_providers';
import { fetchIntegrationUsage, type IntegrationUsage } from '../_services/integration-usage-api';
import { disconnectIntegration } from '../_services/integrations-api';

/** The names, or the count where the names could not be read. */
function Used({ noun, names, count }: { noun: string; names: string[] | null; count: number }) {
  const total = Math.max(count, names?.length ?? 0);
  const unnamed = total - (names?.length ?? 0);
  if (total === 0) return null;
  return (
    <Stack gap="tight">
      <Text size="supporting" weight="emphasis">
        {total === 1 ? `1 ${noun} uses it` : `${total} ${noun}s use it`}
      </Text>
      {names?.map((name, index) => (
        <Text key={`${name}-${index}`} size="supporting" style={{ overflowWrap: 'anywhere' }}>
          {name}
        </Text>
      ))}
      {names !== null && unnamed > 0 && (
        <Text size="supporting" color="muted">
          And {unnamed} more that you cannot see.
        </Text>
      )}
    </Stack>
  );
}

interface DisconnectDialogProps {
  integration: Integration;
  settingsUrl: string;
  onClose: () => void;
  onDisconnected: () => void;
}

export function DisconnectDialog({
  integration,
  settingsUrl,
  onClose,
  onDisconnected,
}: DisconnectDialogProps) {
  const [usage, setUsage] = useState<IntegrationUsage | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    const controller = new AbortController();
    void fetchIntegrationUsage(integration, controller.signal).then((found) => {
      if (!controller.signal.aborted) setUsage(found);
    });
    return () => controller.abort();
  }, [integration]);

  const provider = PROVIDER_LABEL[integration.provider];
  const guide = isFormProvider(integration.provider)
    ? PROVIDER_GUIDES[integration.provider]
    : undefined;

  const lost = withoutEvents(integration.provider)
    ? `Agents lose this connection and its tools. Triggers on ${provider} events stay, and go on starting agents.`
    : `${provider} events stop starting agents, and agents lose this connection and its tools.`;

  async function disconnect() {
    setBusy(true);
    setError(null);
    const res = await disconnectIntegration(integration.name);
    if (res.ok) return onDisconnected();
    setBusy(false);
    setError(res.message);
  }

  return (
    <ConfirmDialog
      open
      title={`Disconnect ${integration.display_name}`}
      description={`Its saved credentials are removed. ${lost}`}
      confirmLabel="Disconnect"
      confirming={busy}
      error={error}
      onConfirm={() => void disconnect()}
      onClose={onClose}
    >
      <Stack gap="snug">
        {usage === null ? (
          <Text size="supporting" color="muted">
            Checking what uses it…
          </Text>
        ) : (
          <>
            <Used noun="trigger" names={usage.triggers} count={integration.triggers} />
            <Used noun="agent" names={usage.agents} count={integration.agents} />
          </>
        )}
        {guide ? (
          <Text size="supporting" color="muted">
            {guide.leftBehind} Remove it in{' '}
            <Anchor href={settingsUrl} target="_blank" rel="noopener noreferrer">
              {provider}
            </Anchor>{' '}
            when you no longer need it.
          </Text>
        ) : (
          <Text size="supporting" color="muted">
            The app stays on GitHub.{' '}
            <Anchor href={settingsUrl} target="_blank" rel="noopener noreferrer">
              Delete the app on GitHub
            </Anchor>{' '}
            when you no longer need it.
          </Text>
        )}
      </Stack>
    </ConfirmDialog>
  );
}
