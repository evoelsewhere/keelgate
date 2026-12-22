'use client';

import { useCallback, useMemo, useState } from 'react';
import { useRouter } from 'next/navigation';
import { ConfirmDialog, Text } from '@keelgate/hades';
import { useTimeZone } from '@keelgate/components';
import type { ScopeOption } from '@keelgate/components';
import type { PAT } from '@keelgate/shared/api';
import { fmtDate } from '@keelgate/utils';
import { revokeToken } from '../_actions/tokens';
import type { TokenUsageStat } from '../_services/usage-server';
import { CreateApiKeyWizard } from './create-api-key-wizard';
import { EditScopesModal } from './edit-scopes-modal';
import { KeysView } from './keys-view';
import type { PATViewModel } from './keys-view';

// ── Keys Tab ──────────────────────────────────────────────────────────────────

interface KeysTabProps {
  initialTokens: PAT[];
  initialError: string | null;
  effectiveScopes: string[];
  /** `effectiveScopes` with vocabulary descriptions and grouping, for the scope pickers. */
  scopeOptions?: ScopeOption[];
  usageStats: TokenUsageStat[];
}

export function KeysTab({
  initialTokens,
  initialError,
  effectiveScopes,
  scopeOptions,
  usageStats,
}: KeysTabProps) {
  const timeZone = useTimeZone();
  const keys = useMemo<PATViewModel[]>(() => {
    const statsById = Object.fromEntries(usageStats.map((s) => [s.token_id, s]));
    return initialTokens.map((pat) => {
      const stat = statsById[pat.id];
      return {
        ...pat,
        requests: stat?.request_count,
        lastUsed: stat ? fmtDate(stat.last_used, timeZone) : undefined,
      };
    });
  }, [initialTokens, usageStats, timeZone]);
  const router = useRouter();

  const [createOpen, setCreateOpen] = useState(false);
  const [revokeCandidate, setRevokeCandidate] = useState<PATViewModel | null>(null);
  const [revokingId, setRevokingId] = useState<string | null>(null);
  const [revokeError, setRevokeError] = useState<string | null>(null);
  const [editScopesCandidate, setEditScopesCandidate] = useState<PATViewModel | null>(null);

  // The wizard stays open on its success step; this only refreshes the list behind it.
  const handleCreated = useCallback(() => router.refresh(), [router]);

  const handleRevokeConfirm = useCallback(
    async (id: string) => {
      setRevokeError(null);
      setRevokingId(id);
      const result = await revokeToken(id);
      setRevokingId(null);
      if (result.ok) {
        setRevokeCandidate(null);
        router.refresh();
      } else {
        setRevokeError(result.message);
      }
    },
    [router],
  );

  const handleScopesUpdated = useCallback(() => {
    router.refresh();
  }, [router]);

  return (
    <>
      <KeysView
        keys={keys}
        error={initialError}
        revokingId={revokingId}
        onCreate={() => setCreateOpen(true)}
        onRevoke={setRevokeCandidate}
        onEditScopes={setEditScopesCandidate}
      />

      {/* Modals */}
      {createOpen && (
        <CreateApiKeyWizard
          availableScopes={effectiveScopes}
          scopeOptions={scopeOptions}
          onClose={() => setCreateOpen(false)}
          onCreated={handleCreated}
        />
      )}
      <ConfirmDialog
        open={!!revokeCandidate}
        title="Revoke API key"
        description="This key will be permanently revoked and any applications using it will lose access immediately. This cannot be undone."
        confirmLabel="Revoke key"
        confirming={revokingId === revokeCandidate?.id}
        error={revokeError}
        onConfirm={() => revokeCandidate && void handleRevokeConfirm(revokeCandidate.id)}
        onClose={() => {
          setRevokeCandidate(null);
          setRevokeError(null);
        }}
      >
        {revokeCandidate && (
          <Text size="caption" mono weight="emphasis">
            {revokeCandidate.name}
          </Text>
        )}
      </ConfirmDialog>
      <EditScopesModal
        pat={editScopesCandidate}
        availableScopes={effectiveScopes}
        scopeOptions={scopeOptions}
        onClose={() => setEditScopesCandidate(null)}
        onUpdated={handleScopesUpdated}
      />
    </>
  );
}
