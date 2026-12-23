/** @tier 3 — profile-scoped. The accounts in other systems that are matched to the person. */
import { Button, Skeleton, Stack, Text } from '@keelgate/hades';
import { ACCOUNT_KIND, PROVIDER_LABEL, ProviderLogo, TimeAgo } from '@keelgate/components';
import { loadErrorMessage } from '@keelgate/lib/load-error';
import type { IntegrationLink } from '@keelgate/shared/api';
import type { LinkedAccountsState } from '../_hooks/use-linked-accounts';
import { Section, Unavailable } from './section';

/** A GitHub name is a handle, set as code; other systems give a person's name. */
function AccountName({ link }: { link: IntegrationLink }) {
  return (
    <Text
      as="span"
      size="supporting"
      color="foreground"
      mono={link.provider === 'github'}
      style={{ overflowWrap: 'anywhere' }}
    >
      {link.external_display_name}
    </Text>
  );
}

function LinkState({ link }: { link: IntegrationLink }) {
  if (link.state === 'none') {
    return (
      <Text size="supporting" color="subtle">
        Not linked
      </Text>
    );
  }
  return (
    <Text size="supporting" color="muted">
      {link.state === 'linked' ? 'Linked as ' : 'Matched by email as '}
      <AccountName link={link} />
      {link.state === 'linked' && link.linked_at && (
        <>
          , <TimeAgo at={link.linked_at} />
        </>
      )}
    </Text>
  );
}

export function LinkedAccounts({
  accounts,
  onUnlink,
}: {
  accounts: LinkedAccountsState;
  onUnlink: (link: IntegrationLink) => void;
}) {
  const { links, loadError, starting } = accounts;
  // The section shows only when some integration offers linking.
  if (links?.length === 0 && !loadError) return null;

  return (
    <Section
      title="Linked accounts"
      description="Link your accounts so that agents know a comment or message is from you."
    >
      {loadError ? (
        <Unavailable>
          <Text size="supporting" color="muted">
            {loadErrorMessage(loadError.status, 'linked accounts')}
          </Text>
          <Button variant="outline" size="sm" responsiveSize="lg" onClick={accounts.reload}>
            Try again
          </Button>
        </Unavailable>
      ) : links === null ? (
        <Skeleton shape="block" width="full" size="md" />
      ) : (
        <Stack gap="comfortable">
          {links.map((link) => {
            const system = PROVIDER_LABEL[link.provider];
            const waiting = starting === link.integration;
            return (
              <Stack
                key={link.integration}
                direction={{ base: 'vertical', md: 'horizontal' }}
                gap="cozy"
                minWidth="none"
              >
                <Stack direction="horizontal" align="center" gap="cozy" grow minWidth="none">
                  <ProviderLogo provider={link.provider} />
                  <Stack gap="none" grow minWidth="none">
                    <Text size="supporting" weight="emphasis" truncate title={link.display_name}>
                      {link.display_name}
                    </Text>
                    <Text size="caption" color="muted">
                      {ACCOUNT_KIND[link.provider]}
                    </Text>
                  </Stack>
                </Stack>
                <Stack grow minWidth="none" justify="center">
                  <LinkState link={link} />
                </Stack>
                <Stack justify="center" shrink>
                  {link.state === 'linked' ? (
                    <Button
                      variant="outline"
                      size="sm"
                      responsiveSize="lg"
                      disabled={starting !== null}
                      aria-label={`Unlink ${system} account in ${link.display_name}`}
                      onClick={() => onUnlink(link)}
                    >
                      Unlink
                    </Button>
                  ) : (
                    <Button
                      variant="outline"
                      size="sm"
                      responsiveSize="lg"
                      disabled={starting !== null}
                      aria-label={
                        waiting ? undefined : `Link ${system} account in ${link.display_name}`
                      }
                      onClick={() => void accounts.link(link.integration)}
                    >
                      {waiting ? `Waiting for ${system}…` : 'Link'}
                    </Button>
                  )}
                </Stack>
              </Stack>
            );
          })}
        </Stack>
      )}
    </Section>
  );
}
