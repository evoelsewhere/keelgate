/** @tier 3 — sign-in-callback-scoped. Promote to src/components/ if a second feature needs this. */
'use client';

import { Button, Card, Icon, Input, Stack, Text } from '@keelgate/hades';
import { AuthShell } from '@keelgate/app/(auth)/_components/auth-shell';
import { NO_TENANTS_MATCH, useTenantSearch } from '@keelgate/components';
import type { SessionTenant } from '@keelgate/server/auth-config';

/** From this many tenants on, the picker has a search field. */
const SEARCH_FROM = 8;

export interface TenantPickerProps {
  /** The tenants the person's claims matched. */
  tenants: SessionTenant[];
  /** The tenant being signed in to, while the request runs. */
  pickingId?: string | null;
  onPick: (tenantId: string) => void;
}

/** Lists the matching tenants in the sign-in card when a sign-in matches more than one. */
export function TenantPicker({ tenants, pickingId, onPick }: TenantPickerProps) {
  const { query, setQuery, shown } = useTenantSearch(tenants);
  const searchable = tenants.length >= SEARCH_FROM;

  return (
    <AuthShell
      title="Choose a tenant"
      description="Your account can sign in to more than one tenant."
      footer={
        <Text size="supporting" color="muted">
          You can switch tenant later from the account menu.
        </Text>
      }
    >
      <Stack gap="snug">
        {searchable ? (
          <Input
            compact
            value={query}
            onChange={(e: React.ChangeEvent<HTMLInputElement>) => setQuery(e.target.value)}
            placeholder="Search tenants"
            aria-label="Search tenants"
          />
        ) : null}
        <Card>
          {/* The space around each row is where its focus ring draws; the card would clip it. */}
          <Stack gap="tight" padding="tight">
            {shown.map((t) => (
              <Button
                key={t.id}
                variant="ghost"
                size="tile"
                fullWidth
                // The row that is opening stays at full strength, so its spinner can be seen.
                disabled={Boolean(pickingId) && pickingId !== t.id}
                aria-busy={pickingId === t.id}
                onClick={() => (pickingId ? undefined : onPick(t.id))}
              >
                {/* A long name wraps, so that two tenants never read the same. */}
                <Stack
                  direction="horizontal"
                  align="center"
                  justify="between"
                  gap="snug"
                  grow
                  minWidth="none"
                  paddingInline="comfortable"
                  paddingBlock="cozy"
                  style={{ minHeight: 48 }}
                >
                  <Stack direction="horizontal" align="center" gap="snug" minWidth="none">
                    <Icon name="building" size="xs" color="subtle" />
                    <Stack minWidth="none" textAlign="start" style={{ overflowWrap: 'anywhere' }}>
                      <Text as="span">{t.displayName}</Text>
                    </Stack>
                  </Stack>
                  <Icon
                    name={pickingId === t.id ? 'loader' : 'chevron-right'}
                    spin={pickingId === t.id}
                    size="xs"
                    color="subtle"
                  />
                </Stack>
              </Button>
            ))}
          </Stack>
        </Card>
        {shown.length === 0 ? (
          <Text size="caption" color="subtle">
            {NO_TENANTS_MATCH}
          </Text>
        ) : null}
      </Stack>
    </AuthShell>
  );
}
