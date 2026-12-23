'use client';

/** @tier 3 — integrations-scoped. GitHub setups that were started and not finished. */

import { useState } from 'react';
import { useRouter } from 'next/navigation';
import { Anchor, Button, ConfirmDialog, Stack, Text } from '@keelgate/hades';
import { ProviderLogo, RecordCard, RecordCardList } from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import type { IntegrationSetup } from '@keelgate/shared/api';
import { fmtDate } from '@keelgate/utils';
import { cancelIntegrationSetup } from '../_services/integrations-api';
import { appsAddress } from '../_utils/github';
import { ConnectGithubDialog } from './connect-github-dialog';

const ownerWords = ({ organization }: IntegrationSetup) =>
  organization ? `Organization ${organization}` : 'Your own account';

const STAGE_WORDS: Record<IntegrationSetup['stage'], string> = {
  created: 'The app was not created on GitHub yet.',
  app_created:
    'The app exists. It is not installed yet, or an owner of the organization still has to approve it.',
};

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
                {ownerWords(setup)}. {STAGE_WORDS[setup.stage]} Expires {fmtDate(setup.expires_at)}.
              </Text>
            }
            footer={
              <Stack direction="horizontal" gap="snug" wrap>
                <Button
                  variant="outline"
                  size="sm"
                  aria-label={`Continue ${setup.name}`}
                  onClick={() =>
                    setup.stage === 'created'
                      ? setRestarting(setup)
                      : router.push(APP_ROUTES.integrations.githubInstalled(setup.id))
                  }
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
        {cancelling && (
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
