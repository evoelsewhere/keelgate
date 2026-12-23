'use client';

/**
 * @tier 3 — integrations-scoped. The page GitHub returns to after it made the App. It hands
 * GitHub's `code` and `state` to the server once and sends the person on to install the App.
 */

import { useEffect, useRef, useState } from 'react';
import Link from 'next/link';
import { useSearchParams } from 'next/navigation';
import { Button, EmptyState, Stack } from '@keelgate/hades';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { exchangeGithubSetup } from '../_services/integrations-api';
import { leaveTo } from '../_utils/leave';
import { ConnectGithubDialog } from './connect-github-dialog';

/** A refused exchange removes the setup here, and nothing removes the App there. */
const APP_STAYS =
  'If GitHub already created the app, it stays there: delete it in the developer settings of its owner on GitHub, or choose another app name when you start again.';

const NOTHING_TO_FINISH =
  'This address has nothing to finish. A setup that was started is listed on the Integrations page.';

export function GithubCreated() {
  const params = useSearchParams();
  // GitHub's code works once, and an effect can run twice.
  const sent = useRef(false);
  const [failure, setFailure] = useState<string | null>(null);
  const [starting, setStarting] = useState(false);

  useEffect(() => {
    if (sent.current) return;
    sent.current = true;
    const code = params.get('code');
    const state = params.get('state');
    // Out of the address and the history before anything else can read them.
    window.history.replaceState(null, '', window.location.pathname);

    async function exchange() {
      if (!code || !state) return setFailure(NOTHING_TO_FINISH);
      const res = await exchangeGithubSetup({ code, state });
      if (!res.ok) return setFailure(`${res.message.replace(/\.$/, '')}. ${APP_STAYS}`);
      if (!leaveTo(res.data.install_url)) {
        setFailure('The address of GitHub is not safe to open. Ask the operator to check it.');
      }
    }
    void exchange();
  }, [params]);

  if (failure === null) {
    return (
      <Stack aria-busy="true" role="status">
        <EmptyState
          icon="network"
          title="Saving the app"
          description="Next, GitHub asks which repositories the app may work on."
        />
      </Stack>
    );
  }

  return (
    <Stack role="alert">
      <EmptyState
        icon="triangle-alert"
        title="GitHub is not connected"
        description={failure}
        action={
          <Stack direction="horizontal" gap="snug" wrap justify="center">
            <Button onClick={() => setStarting(true)}>Start again</Button>
            <Button variant="outline" asChild>
              <Link href={APP_ROUTES.integrations.list}>Back to Integrations</Link>
            </Button>
          </Stack>
        }
      />
      {starting && <ConnectGithubDialog onClose={() => setStarting(false)} />}
    </Stack>
  );
}
