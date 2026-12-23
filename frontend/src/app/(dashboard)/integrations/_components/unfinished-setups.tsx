'use client';

/** @tier 3 — integrations-scoped. Setups that were started and not finished. */

import { useState } from 'react';
import { useRouter } from 'next/navigation';
import { Anchor, Button, ConfirmDialog, Stack, Text } from '@keelgate/hades';
import { PROVIDER_LABEL, ProviderLogo, RecordCard, RecordCardList } from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import type { IntegrationSetup } from '@keelgate/shared/api';
import { fmtDate } from '@keelgate/utils';
import { isFormProvider } from '../_providers';
import { cancelIntegrationSetup } from '../_services/integrations-api';
import { appsAddress } from '../_utils/github';
import { ConnectGithubDialog } from './connect-github-dialog';
import { ConnectProviderDialog } from './connect-provider-dialog';

const ownerWords = ({ organization }: IntegrationSetup) =>
  organization ? `Organization ${organization}` : 'Your own account';

const STAGE_WORDS: Record<IntegrationSetup['stage'], string> = {
  created: 'The app was not created on GitHub yet.',
  app_created:
    'The app exists. It is not installed yet, or an owner of the organization still has to approve it.',
};

/** What the row says about where the setup stands. */
function standingOf(setup: IntegrationSetup): string {
  return isFormProvider(setup.provider)
    ? `${PROVIDER_LABEL[setup.provider]}. Waiting for its values.`
    : `${ownerWords(setup)}. ${STAGE_WORDS[setup.stage]}`;
}

interface UnfinishedSetupsProps {
  setups: IntegrationSetup[];
  /** Reads the setups again after one was cancelled. */
  onChanged: () => void;
}

export function UnfinishedSetups({ setups, onChanged }: UnfinishedSetupsProps) {
  const router = useRouter();
  const [restarting, setRestarting] = useState<IntegrationSetup | null>(null);
  const [cancelling, setCancelling] = useState<IntegrationSetup | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [continuing, setContinuing] = useState<IntegrationSetup | null>(null);

  function resume(setup: IntegrationSetup) {
    if (isFormProvider(setup.provider)) return setContinuing(setup);
    if (setup.stage === 'created') return setRestarting(setup);
    router.push(APP_ROUTES.integrations.githubInstalled(setup.id));
  }

  function close() {
    setCancelling(null);
    setError(null);
  }

  async function cancel(setup: IntegrationSetup) {
    setBusy(true);
    setError(null);
    const res = await cancelIntegrationSetup(setup.id);
    setBusy(false);
    if (!res.ok && res.status !== 404) return setError(res.message);
    close();
    onChanged();
  }

  if (setups.length === 0) return null;

  return (
    <Stack gap="snug" data-slot="unfinished-setups">
      <Text size="supporting" weight="emphasis">
        Unfinished setups
      </Text>
      <RecordCardList>
        {setups.map((setup) => (
          <RecordCard
            key={setup.id}
            title={setup.name}
            mono
            leading={<ProviderLogo provider={setup.provider} />}
            subtitle={
              <Text size="caption" color="muted" style={{ overflowWrap: 'anywhere' }}>
                {standingOf(setup)} Expires {fmtDate(setup.expires_at)}.
              </Text>
            }
            footer={
              <Stack direction="horizontal" gap="snug" wrap>
                <Button
                  variant="outline"
                  size="sm"
                  aria-label={`Continue ${setup.name}`}
                  onClick={() => resume(setup)}
                >
                  Continue
                </Button>
                <Button
                  variant="ghost"
                  size="sm"
                  aria-label={`Cancel ${setup.name}`}
                  onClick={() => setCancelling(setup)}
                >
                  Cancel
                </Button>
              </Stack>
            }
          />
        ))}
      </RecordCardList>

      {restarting && (
        <ConnectGithubDialog
          replaces={restarting}
          onClose={() => {
            setRestarting(null);
            // The old setup may be gone and a new one saved.
            onChanged();
          }}
        />
      )}
      {continuing && isFormProvider(continuing.provider) && (
        <ConnectProviderDialog
          provider={continuing.provider}
          setup={continuing}
          onClose={() => {
            setContinuing(null);
            onChanged();
          }}
        />
      )}
      <ConfirmDialog
        open={cancelling !== null}
        title="Cancel setup"
        description={`Stop setting up ${cancelling?.name ?? ''} and remove what was saved for it?`}
        confirmLabel="Cancel setup"
        confirming={busy}
        error={error}
        onConfirm={() => cancelling && void cancel(cancelling)}
        onClose={close}
      >
        {cancelling && isFormProvider(cancelling.provider) && (
          <Text size="supporting" color="muted">
            Anything you made in {PROVIDER_LABEL[cancelling.provider]} for it stays there.
          </Text>
        )}
        {cancelling && !isFormProvider(cancelling.provider) && (
          <Text size="supporting" color="muted">
            An app that was already created stays on GitHub. Delete it in{' '}
            <Anchor
              href={appsAddress(cancelling.organization)}
              target="_blank"
              rel="noopener noreferrer"
            >
              the list of apps on GitHub
            </Anchor>
            .
          </Text>
        )}
      </ConfirmDialog>
    </Stack>
  );
}
