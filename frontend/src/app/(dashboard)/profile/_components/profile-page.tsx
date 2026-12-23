'use client';

/**
 * @tier 3 — profile-scoped. The signed-in person, the accounts linked to them, what they may do,
 * their API keys and this session.
 */

import { useEffect, useState } from 'react';
import { Alert, Avatar, Button, Callout, ConfirmDialog, Stack, Text } from '@keelgate/hades';
import { PageHeader, PROVIDER_LABEL } from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { useLogout } from '@keelgate/lib/use-logout';
import type { ListPATsResult } from '@keelgate/server/services/identity-server';
import type { IntegrationLink } from '@keelgate/shared/api';
import { useLinkedAccounts } from '../_hooks/use-linked-accounts';
import type { LinkNotice } from '../_types';
import { KeysSection } from './keys-section';
import { LinkedAccounts } from './linked-accounts';
import { PermissionsSection, type Explain } from './permissions-section';
import { Section } from './section';

/** One line for each reason a link did not happen, by the code the backend or the callback gives. */
const LINK_ERRORS: Record<string, string> = {
  account_already_linked: 'That account is already linked to another person.',
  wrong_organization: "That account is not in the integration's organization.",
  conflict: 'Another link was in progress. Try again.',
  sign_in_failed: 'The provider refused the sign-in.',
  linking_unavailable: 'Linking is not available for this integration.',
  linking_not_supported: 'Linking is not available for this integration.',
  forbidden: 'Someone else started this sign-in.',
  person_required: 'Sign in as a person to link an account.',
  invalid_state: 'The sign-in expired. Link the account again.',
  unauthorized: 'Session expired. Sign in again.',
  cancelled: 'The sign-in was cancelled.',
};

/** What an unlink changes. A Slack integration can also match a sender by the email Slack confirmed. */
function unlinkDescription(link: IntegrationLink): string {
  const unlinked = `At once, events from ${link.external_display_name} in ${link.display_name} are no longer matched to you through this link.`;
  return link.provider === 'slack'
    ? `${unlinked} If the integration matches by email, they can still be matched to you by email.`
    : unlinked;
}

/** The line for a code from the address bar. A code such as `__proto__` is no key of the table. */
function linkErrorLine(code: string, fallback: string): string {
  return (Object.hasOwn(LINK_ERRORS, code) ? LINK_ERRORS[code] : undefined) ?? fallback;
}

/** The result of a sign-in that just came back, or a sign-in that could not start. */
function LinkNoticeBanner({
  notice,
  links,
  startError,
}: {
  notice: LinkNotice | null;
  links: IntegrationLink[] | null;
  startError: string | null;
}) {
  if (startError !== null) {
    return (
      <Alert variant="error">
        {linkErrorLine(startError, 'Could not start the sign-in. Try again.')}
      </Alert>
    );
  }
  if (notice === null) return null;
  if ('error' in notice) {
    return (
      <Alert variant="error">
        {linkErrorLine(notice.error, 'Could not link the account. Try again.')}
      </Alert>
    );
  }
  // Said only while the list confirms it: the address alone is not proof of a link.
  const link = links?.find((l) => l.integration === notice.linked && l.state === 'linked');
  if (!link) return null;
  return (
    <Callout variant="success">
      <Text size="supporting">
        {PROVIDER_LABEL[link.provider]} account linked as {link.external_display_name}.
      </Text>
    </Callout>
  );
}

/** The session the page is read in. Other sessions cannot be listed: the platform keeps no list. */
function ThisSession() {
  const { logout, isLoggingOut } = useLogout();
  return (
    <Section
      title="This session"
      description="Signing out ends this session on this browser at once. Your other browsers, your API keys and your linked accounts keep working."
    >
      <Stack direction="horizontal">
        <Button variant="outline" responsiveSize="lg" disabled={isLoggingOut} onClick={logout}>
          {isLoggingOut ? 'Signing out…' : 'Sign out of this browser'}
        </Button>
      </Stack>
    </Section>
  );
}

export interface ProfilePageProps {
  /** The person, from identity, or from the session when identity is unavailable. */
  name: string;
  email: string;
  principalId: string;
  tenantId: string;
  explain: Explain;
  tokens: ListPATsResult;
  /** The result of a link sign-in that just returned to this page. */
  notice?: LinkNotice | null;
}

export function ProfilePage({
  name,
  email,
  principalId,
  tenantId,
  explain,
  tokens,
  notice = null,
}: ProfilePageProps) {
  const accounts = useLinkedAccounts();
  const [unlinking, setUnlinking] = useState<IntegrationLink | null>(null);
  const [confirming, setConfirming] = useState(false);
  const [unlinkFailed, setUnlinkFailed] = useState(false);

  // The notice is shown once: a reload of the page does not repeat it.
  useEffect(() => {
    if (notice !== null) window.history.replaceState(null, '', APP_ROUTES.profile);
  }, [notice]);

  // Opening and closing both clear the failure of an earlier attempt.
  const openUnlink = (link: IntegrationLink | null) => {
    setUnlinking(link);
    setUnlinkFailed(false);
  };
  const closeUnlink = () => openUnlink(null);
  const confirmUnlink = async () => {
    if (unlinking === null) return;
    setConfirming(true);
    const error = await accounts.unlink(unlinking.integration);
    setConfirming(false);
    if (error === null) closeUnlink();
    else setUnlinkFailed(true);
  };

  return (
    <Stack gap="comfortable" style={{ maxWidth: '60rem' }}>
      <PageHeader
        title={name}
        leading={<Avatar name={name} size="md" />}
        facts={[
          { label: 'Email', value: email },
          { label: 'User ID', value: principalId, icon: 'user', mono: true, copy: principalId },
          { label: 'Tenant', value: tenantId, icon: 'building', mono: true },
        ]}
      />
      <LinkNoticeBanner notice={notice} links={accounts.links} startError={accounts.startError} />
      <LinkedAccounts accounts={accounts} onUnlink={openUnlink} />
      <PermissionsSection explain={explain} />
      <KeysSection tokens={tokens} />
      <ThisSession />

      <ConfirmDialog
        open={unlinking !== null}
        onClose={closeUnlink}
        title={
          unlinking
            ? `Unlink ${unlinking.external_display_name} on ${PROVIDER_LABEL[unlinking.provider]}?`
            : ''
        }
        description={unlinking ? unlinkDescription(unlinking) : ''}
        confirmLabel="Unlink"
        onConfirm={() => void confirmUnlink()}
        confirming={confirming}
        error={unlinkFailed ? 'Could not unlink the account. Try again.' : null}
      />
    </Stack>
  );
}
