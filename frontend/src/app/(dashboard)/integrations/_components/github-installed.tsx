'use client';

/**
 * @tier 3 — integrations-scoped. The page GitHub returns to after the App was installed. It asks
 * the server to finish the setup and reads nothing from the address but the setup's id: GitHub's
 * parameters can be forged.
 */

import { useCallback, useEffect, useRef, useState } from 'react';
import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { Button, EmptyState, Stack } from '@keelgate/hades';
import { useBrand } from '@keelgate/theme/brand-provider';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { CONNECT_POLL_MS, CONNECT_POLLS } from '../_hooks/use-integration';
import {
  fetchIntegration,
  fetchIntegrationSetups,
  finishGithubSetup,
} from '../_services/integrations-api';

type View =
  | { kind: 'checking' }
  | { kind: 'waiting'; installUrl: string | null }
  | { kind: 'connecting'; name: string; polls: number }
  | { kind: 'failed'; title: string; message: string; canRetry: boolean };

export function GithubInstalled({ id }: { id: string }) {
  const router = useRouter();
  const { productName } = useBrand();
  const [view, setView] = useState<View>({ kind: 'checking' });
  const started = useRef(false);

  const open = useCallback(
    (name: string) => router.replace(APP_ROUTES.integrations.detail(name)),
    [router],
  );

  /** Finishes the setup and says what to show. Nothing when the page is left. */
  const finish = useCallback(async (): Promise<View | null> => {
    const res = await finishGithubSetup(id);
    if (!res.ok) {
      return res.status === 404
        ? {
            kind: 'failed',
            title: 'This setup is not open any more',
            message:
              'It is already finished, or it expired. Look for it on the Integrations page, or connect GitHub again there.',
            canRetry: false,
          }
        : {
            kind: 'failed',
            title: 'GitHub is not connected',
            message: res.message,
            canRetry: true,
          };
    }
    if (res.data.status === 'waiting') {
      const setups = await fetchIntegrationSetups();
      const setup = setups.data?.setups.find((s) => s.id === id);
      return { kind: 'waiting', installUrl: setup?.install_url || null };
    }
    const { name, state } = res.data.integration;
    if (state !== 'connected') return { kind: 'connecting', name, polls: 0 };
    open(name);
    return null;
  }, [id, open]);

  const show = useCallback((next: View | null) => {
    if (next) setView(next);
  }, []);

  useEffect(() => {
    if (started.current) return;
    started.current = true;
    void finish().then(show);
  }, [finish, show]);

  useEffect(() => {
    if (view.kind !== 'connecting') return;
    const controller = new AbortController();
    const timer = setTimeout(() => {
      void fetchIntegration(view.name, controller.signal).then((result) => {
        if (controller.signal.aborted) return;
        const polls = view.polls + 1;
        // The integration's page goes on watching it, so a slow start ends there too.
        if (result.data?.state === 'connected' || polls >= CONNECT_POLLS) open(view.name);
        else setView({ ...view, polls });
      });
    }, CONNECT_POLL_MS);
    return () => {
      clearTimeout(timer);
      controller.abort();
    };
  }, [view, open]);

  function retry() {
    setView({ kind: 'checking' });
    void finish().then(show);
  }

  const back = (
    <Button variant="ghost" asChild>
      <Link href={APP_ROUTES.integrations.list}>Back to Integrations</Link>
    </Button>
  );

  if (view.kind === 'checking' || view.kind === 'connecting') {
    return (
      <Stack aria-busy="true" role="status">
        <EmptyState
          icon="network"
          title={view.kind === 'checking' ? 'Checking the installation' : 'Connecting GitHub'}
          description={
            view.kind === 'checking'
              ? `${productName} asks GitHub where the app is installed.`
              : `${productName} is setting up events and tools. This takes a moment.`
          }
        />
      </Stack>
    );
  }

  if (view.kind === 'waiting') {
    return (
      <EmptyState
        icon="network"
        title="Waiting for the installation"
        description="GitHub does not show the app as installed yet. If an owner of the organization has to approve it, ask them to. The setup is kept for 7 days, and you can continue it from the Integrations page."
        action={
          <Stack direction="horizontal" gap="snug" wrap justify="center">
            <Button onClick={retry}>Check again</Button>
            {view.installUrl && (
              <Button variant="outline" asChild>
                <Link href={view.installUrl}>Install on GitHub</Link>
              </Button>
            )}
            {back}
          </Stack>
        }
      />
    );
  }

  return (
    <Stack role="alert">
      <EmptyState
        icon="triangle-alert"
        title={view.title}
        description={view.message}
        action={
          <Stack direction="horizontal" gap="snug" wrap justify="center">
            {view.canRetry && <Button onClick={retry}>Check again</Button>}
            {back}
          </Stack>
        }
      />
    </Stack>
  );
}
