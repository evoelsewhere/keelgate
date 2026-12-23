'use client';

/** @tier 3 — profile-scoped. The person's API keys; they are managed on their own page. */
import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { Anchor, Button, Stack, StatusDot, Text } from '@keelgate/hades';
import { LocalTime, useNow } from '@keelgate/components';
import { loadErrorMessage } from '@keelgate/lib/load-error';
import { APP_ROUTES } from '@keelgate/lib/routing';
import type { ListPATsResult } from '@keelgate/server/services/identity-server';
import { fmtExpiry } from '@keelgate/utils';
import { keyStatus } from '../../model-gateway/keys/_components/key-words';
import { Section, Unavailable } from './section';

export function KeysSection({ tokens }: { tokens: ListPATsResult }) {
  const router = useRouter();
  const now = useNow();
  const keys = tokens.ok
    ? tokens.tokens.filter((key) => !key.revoked_at).sort((a, b) => a.name.localeCompare(b.name))
    : [];

  return (
    <Section
      title="API keys"
      action={
        <Anchor asChild>
          <Link href={APP_ROUTES.modelGateway.keys}>Manage API keys</Link>
        </Anchor>
      }
    >
      {!tokens.ok ? (
        <Unavailable>
          <Text size="supporting" color="muted">
            {loadErrorMessage(tokens.status, 'API keys')}
          </Text>
          <Button variant="outline" size="sm" responsiveSize="lg" onClick={() => router.refresh()}>
            Try again
          </Button>
        </Unavailable>
      ) : keys.length === 0 ? (
        <Text size="supporting" color="muted">
          You have no API keys.
        </Text>
      ) : (
        <Stack gap="cozy">
          {keys.map((key) => {
            const status = keyStatus(key, now);
            return (
              <Stack
                key={key.id}
                direction={{ base: 'vertical', md: 'horizontal' }}
                gap="none"
                minWidth="none"
              >
                <Stack grow minWidth="none">
                  <Text size="supporting" weight="emphasis" style={{ overflowWrap: 'anywhere' }}>
                    {key.name}
                  </Text>
                </Stack>
                <Stack direction="horizontal" align="center" gap="cozy" shrink>
                  <Stack direction="horizontal" align="center" gap="snug" style={{ width: '7rem' }}>
                    <StatusDot status={status.dot} size="sm" aria-hidden />
                    <Text as="span" size="supporting">
                      {status.label}
                    </Text>
                  </Stack>
                  <Stack style={{ width: '9rem' }}>
                    <Text size="supporting" color="muted">
                      {status.state === 'expired' ? 'Ended ' : 'Ends '}
                      <LocalTime at={key.expires_at} format={fmtExpiry} />
                    </Text>
                  </Stack>
                </Stack>
              </Stack>
            );
          })}
        </Stack>
      )}
    </Section>
  );
}
