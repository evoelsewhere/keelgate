'use client';

import { useCallback, useMemo, useState } from 'react';
import { useRouter } from 'next/navigation';

import type { ScopeOption } from '@keelgate/components';
import type { PAT } from '@keelgate/shared/api';
import { createToken, revokeToken, updateTokenScopes } from '../_actions/tokens';
import { RevokeKeyDialog } from '../keys/_components/revoke-key-dialog';
import type { TokenUsageStat } from '../_services/usage-server';
import { CreateApiKeyWizard } from './create-api-key-wizard';
import { EditScopesModal } from './edit-scopes-modal';
import { KeysView, type KeyRow } from '../keys/_components/keys-view';

// ── Keys Tab ──────────────────────────────────────────────────────────────────

interface KeysTabProps {
  initialTokens: PAT[];
  initialError: string | null;
  effectiveScopes: string[];
  /** `effectiveScopes` with vocabulary descriptions and grouping, for the scope pickers. */
  scopeOptions?: ScopeOption[];
  /** Null when the usage did not load: the keys still list, without their figures. */
  usageStats: TokenUsageStat[] | null;
}

export function KeysTab({
  initialTokens,
  initialError,
  effectiveScopes,
  scopeOptions,
  usageStats,
}: KeysTabProps) {
  const keys = useMemo<KeyRow[]>(() => {
    if (usageStats === null) return initialTokens.map((pat) => ({ ...pat, lastUsedAt: null }));
    const statsById = Object.fromEntries(usageStats.map((s) => [s.token_id, s]));
    return initialTokens.map((pat) => {
      const stat = statsById[pat.id];
      return { ...pat, requests: stat?.request_count ?? 0, lastUsedAt: stat?.last_used };
    });
  }, [initialTokens, usageStats]);
  const router = useRouter();

  const [createOpen, setCreateOpen] = useState(false);
  const [revokeCandidate, setRevokeCandidate] = useState<KeyRow | null>(null);
  const [revokingId, setRevokingId] = useState<string | null>(null);
  const [revokeError, setRevokeError] = useState<string | null>(null);
  const [editScopesCandidate, setEditScopesCandidate] = useState<KeyRow | null>(null);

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
        // A 503 can come before or after the service has ended the key's access.
        setRevokeError(
          result.status === 503
            ? 'The key was not fully revoked and may still work. Try again.'
            : result.message,
        );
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
        onRetry={() => router.refresh()}
      />

      {/* Modals */}
      {createOpen && (
        <CreateApiKeyWizard
          availableScopes={effectiveScopes}
          scopeOptions={scopeOptions}
          onClose={() => setCreateOpen(false)}
          onCreated={handleCreated}
          create={createToken}
        />
      )}
      <RevokeKeyDialog
        name={revokeCandidate?.name ?? null}
        revoking={revokingId === revokeCandidate?.id}
        error={revokeError}
        onConfirm={() => revokeCandidate && void handleRevokeConfirm(revokeCandidate.id)}
        onClose={() => {
          setRevokeCandidate(null);
          setRevokeError(null);
        }}
      />
      <EditScopesModal
        pat={editScopesCandidate}
        availableScopes={effectiveScopes}
        scopeOptions={scopeOptions}
        onClose={() => setEditScopesCandidate(null)}
        onUpdated={handleScopesUpdated}
        update={updateTokenScopes}
      />
    </>
  );
}
