import { getSession, isSessionValid } from '@keelgate/server/session';
import { loadErrorMessage } from '@keelgate/lib/load-error';
import { fetchRoles, fetchScopesExplain, fetchVocabulary } from '../_services/policy-server';
import { EvaluateTab } from '../_components/evaluate-tab';

export default async function EvaluatePage() {
  const session = await getSession();
  if (!isSessionValid(session)) {
    return (
      <EvaluateTab
        initialExplain={null}
        availableScopes={[]}
        roles={[]}
        initialError="Not authenticated"
      />
    );
  }

  const [explainResult, vocabResult, rolesResult] = await Promise.all([
    fetchScopesExplain(session.accessToken),
    fetchVocabulary(session.accessToken, session.tenantId),
    fetchRoles(session.accessToken, session.tenantId),
  ]);

  const scopes = vocabResult.ok ? (vocabResult.data.scopes ?? []).map((s) => s.scope) : [];
  const roles = rolesResult.ok ? (rolesResult.data.roles ?? []) : [];

  return (
    <EvaluateTab
      initialExplain={explainResult.ok ? explainResult.data : null}
      availableScopes={scopes}
      roles={roles.map(({ role, scopes: held }) => ({ role, scopes: held ?? [] }))}
      initialError={explainResult.ok ? null : loadErrorMessage(explainResult.status, 'your scopes')}
    />
  );
}
