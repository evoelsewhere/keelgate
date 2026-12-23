'use client';

import { useCallback, useEffect, useState } from 'react';
import { isSafeUrl } from '@keelgate/lib/safe-url';
import type { IntegrationLink } from '@keelgate/shared/api';
import {
  fetchIntegrationLinks,
  removeIntegrationLink,
  startIntegrationLink,
} from '../_services/integration-links-api';
import type { LinkError } from '../_services/integration-links-api';

export interface LinkedAccountsState {
  /** Null until the first load answers. */
  links: IntegrationLink[] | null;
  loadError: LinkError | null;
  /** The integration whose sign-in is being opened. */
  starting: string | null;
  /** The error code of a sign-in that could not be started. */
  startError: string | null;
  /** Reads the list again after it did not load. */
  reload(): void;
  /** Sends the browser to the outside system's sign-in page. */
  link(integration: string): Promise<void>;
  /** Removes a link and reloads the list. Resolves to the failure, or null. */
  unlink(integration: string): Promise<LinkError | null>;
}

/** The signed-in person's linked accounts, read and changed through the BFF. */
export function useLinkedAccounts(): LinkedAccountsState {
  const [links, setLinks] = useState<IntegrationLink[] | null>(null);
  const [loadError, setLoadError] = useState<LinkError | null>(null);
  const [starting, setStarting] = useState<string | null>(null);
  const [startError, setStartError] = useState<string | null>(null);

  // Counts the reads asked for: "Try again" adds one.
  const [attempt, setAttempt] = useState(0);
  useEffect(() => {
    const controller = new AbortController();
    void fetchIntegrationLinks(controller.signal).then((result) => {
      if (controller.signal.aborted) return;
      setLinks(result.data);
      setLoadError(result.error);
    });
    return () => controller.abort();
  }, [attempt]);

  const reload = useCallback(() => {
    setLoadError(null);
    setAttempt((n) => n + 1);
  }, []);

  const link = useCallback(async (integration: string) => {
    setStarting(integration);
    setStartError(null);
    const result = await startIntegrationLink(integration);
    if (result.error === null && isSafeUrl(result.data)) {
      // The row stays in its waiting state until the browser leaves the page.
      window.location.assign(result.data);
      return;
    }
    setStarting(null);
    setStartError(result.error?.code ?? 'failed');
  }, []);

  const unlink = useCallback(async (integration: string) => {
    const error = await removeIntegrationLink(integration);
    if (error !== null) return error;
    setLinks(
      (current) =>
        current?.map((link) =>
          link.integration === integration
            ? { ...link, state: 'none', external_display_name: undefined, linked_at: undefined }
            : link,
        ) ?? null,
    );
    // The reload shows an email match that takes the link's place. A failed one keeps the row unlinked.
    const reloaded = await fetchIntegrationLinks();
    if (reloaded.error === null) setLinks(reloaded.data);
    return null;
  }, []);

  return { links, loadError, starting, startError, link, unlink, reload };
}
