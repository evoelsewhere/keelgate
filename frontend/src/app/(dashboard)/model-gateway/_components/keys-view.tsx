'use client';

/**
 * @tier 3 — model-gateway-scoped. The API keys page without its dialogs or server actions: the
 * header, one card per key, and the empty and error states. `KeysTab` owns the state and the
 * dialogs; this is what they sit on, and what the Storybook story renders.
 */
import Link from 'next/link';
import {
  Alert,
  Button,
  Card,
  CardContent,
  CardHeader,
  EmptyState,
  Grid,
  Icon,
  Progress,
  Stack,
  Text,
} from '@keelgate/hades';
import { ScopeChipList, useIsDesktop, useTimeZone } from '@keelgate/components';
import type { PAT } from '@keelgate/shared/api';
import { fmtExpiry, fmtNumCompact, isExpired } from '@keelgate/utils';
import { GatewayPageHeader } from './gateway-page-header';
import { StatusLabel } from './status-label';

// ── View model ────────────────────────────────────────────────────────────────

export interface PATViewModel extends PAT {
  spend?: number;
  spendLimit?: number;
  requests?: number;
  lastUsed?: string;
}

// ── Helpers ───────────────────────────────────────────────────────────────────

/** The state of the spend against its limit, as the colour of a small dot beside the figure. */
function spendStatus(percent: number): 'healthy' | 'degraded' | 'error' {
  if (percent > 80) return 'error';
  if (percent > 60) return 'degraded';
  return 'healthy';
}

function KeyField({ label, children }: { label: string; children: string }) {
  return (
    <Stack gap="none" minWidth="none">
      <Text size="caption" color="subtle">
        {label}
      </Text>
      <Text size="supporting" mono truncate title={children}>
        {children}
      </Text>
    </Stack>
  );
}

// ── Key Card ──────────────────────────────────────────────────────────────────

interface KeyCardProps {
  pat: PATViewModel;
  onRevoke: () => void;
  onEditScopes: () => void;
  revoking: boolean;
  /** Icon buttons are 36 px on a phone and 28 px on a pointer device. */
  touch: boolean;
}

function KeyCard({ pat, onRevoke, onEditScopes, revoking, touch }: KeyCardProps) {
  const timeZone = useTimeZone();
  const revoked = !!pat.revoked_at;
  const expired = !revoked && isExpired(pat.expires_at);
  const iconSize = touch ? 'icon' : 'icon-sm';

  const hasSpend = pat.spend !== undefined && pat.spendLimit !== undefined && pat.spendLimit > 0;
  const spendPercent = hasSpend ? ((pat.spend ?? 0) / (pat.spendLimit ?? 1)) * 100 : 0;

  return (
    <Stack disabled={revoking} minWidth="none">
      <Card>
        <CardHeader compact>
          <Stack direction="horizontal" align="center" justify="between" gap="snug">
            <Stack gap="tight" minWidth="none">
              <Text size="supporting" weight="strong" truncate title={pat.name}>
                {pat.name}
              </Text>
              <StatusLabel
                status={revoked ? 'muted' : expired ? 'error' : 'healthy'}
                size="caption"
                muted={revoked}
              >
                {revoked ? 'Revoked' : expired ? 'Expired' : 'Active'}
              </StatusLabel>
            </Stack>
            <Stack direction="horizontal" align="center" gap="tight" shrink>
              <Button
                asChild
                variant="ghost"
                size={iconSize}
                aria-label={`View logs for ${pat.name}`}
              >
                <Link href={`/model-gateway/logs?key=${pat.id}`}>
                  <Icon name="scroll-text" size="2xs" />
                </Link>
              </Button>
              <Button
                variant="ghost"
                size={iconSize}
                aria-label={`Edit permissions for ${pat.name}`}
                disabled={revoked || expired}
                onClick={onEditScopes}
              >
                <Icon name="edit" size="2xs" />
              </Button>
              <Button
                variant="ghost"
                size={iconSize}
                aria-label={`Revoke key ${pat.name}`}
                disabled={revoking || revoked}
                onClick={onRevoke}
              >
                <Icon name="trash" size="2xs" />
              </Button>
            </Stack>
          </Stack>
        </CardHeader>

        <CardContent>
          <Stack gap="cozy">
            <Grid cols={{ base: 2, md: 4 }} gap="snug">
              <KeyField label="Requests">
                {pat.requests !== undefined ? fmtNumCompact(pat.requests) : '—'}
              </KeyField>
              <KeyField label="Last used">{pat.lastUsed ?? '—'}</KeyField>
              <KeyField label="Created">{fmtExpiry(pat.created_at, timeZone)}</KeyField>
              <KeyField label="Expires">{fmtExpiry(pat.expires_at, timeZone)}</KeyField>
            </Grid>

            {pat.scopes && pat.scopes.length > 0 && (
              <Stack gap="tight">
                <Text size="caption" color="subtle">
                  Permissions
                </Text>
                <ScopeChipList scopes={pat.scopes} maxRows={2} />
              </Stack>
            )}

            {hasSpend && (
              <Stack gap="snug">
                <Stack direction="horizontal" justify="between" align="center" gap="snug">
                  <Text size="caption" color="subtle">
                    Spend / limit
                  </Text>
                  <Stack direction="horizontal" align="center" gap="snug">
                    <StatusLabel status={spendStatus(spendPercent)} size="caption" muted>
                      {`${Math.round(spendPercent)}%`}
                    </StatusLabel>
                    <Text size="supporting" mono tabular>
                      ${(pat.spend ?? 0).toFixed(2)} / ${(pat.spendLimit ?? 0).toFixed(2)}
                    </Text>
                  </Stack>
                </Stack>
                <Progress value={spendPercent} max={100} size="md" label="Spend usage" />
              </Stack>
            )}
          </Stack>
        </CardContent>
      </Card>
    </Stack>
  );
}

// ── Keys view ─────────────────────────────────────────────────────────────────

export interface KeysViewProps {
  keys: PATViewModel[];
  error: string | null;
  /** The key whose revoke is in flight. */
  revokingId: string | null;
  onCreate: () => void;
  onRevoke: (key: PATViewModel) => void;
  onEditScopes: (key: PATViewModel) => void;
}

export function KeysView({
  keys,
  error,
  revokingId,
  onCreate,
  onRevoke,
  onEditScopes,
}: KeysViewProps) {
  const isDesktop = useIsDesktop();
  const buttonSize = isDesktop ? 'md' : 'lg';

  return (
    <Stack gap="comfortable">
      <GatewayPageHeader
        title="API keys"
        description="Create keys for agents and tools, and see how each one is used."
        actions={
          <Button size={buttonSize} onClick={onCreate}>
            <Icon name="plus" size="2xs" />
            Create key
          </Button>
        }
      />

      {error ? (
        <Alert variant="error">
          <Icon name="alert-circle" size="2xs" color="status-error" />
          <Text size="caption" color="muted">
            {error}
          </Text>
        </Alert>
      ) : keys.length === 0 ? (
        <EmptyState
          icon="key"
          title="No API keys yet"
          description="Create a key to start making requests to the inference gateway."
          action={
            <Button size={buttonSize} onClick={onCreate}>
              Create your first key
            </Button>
          }
        />
      ) : (
        <Stack gap="snug">
          {keys.map((key) => (
            <KeyCard
              key={key.id}
              pat={key}
              onRevoke={() => onRevoke(key)}
              onEditScopes={() => onEditScopes(key)}
              revoking={revokingId === key.id}
              touch={!isDesktop}
            />
          ))}
        </Stack>
      )}
    </Stack>
  );
}
