import { getSession, isSessionValid } from '@keelgate/server/session';
import { fetchGrants, fetchVocabulary } from '../_services/policy-server';
import { toScopeOption } from '@keelgate/components/scope-option';
import { loadGrantAttribution } from '../_services/grant-attribution';
import { GrantsTab } from '../_components/grants-tab';

const PAGE_LIMIT = 50;

interface Props {
  searchParams: Promise<{ page?: string }>;
}

export default async function GrantsPage({ searchParams }: Props) {
  const session = await getSession();
  if (!isSessionValid(session)) {
    return (
      <GrantsTab
        initialGrants={[]}
        availableScopes={[]}
        patAttribution={{}}
        userAttribution={{}}
        initialError="Not authenticated"
        page={1}
        limit={PAGE_LIMIT}
        total={0}
      />
    );
  }

  const { page: pageParam } = await searchParams;
  const page = Math.max(1, parseInt(pageParam ?? '1', 10) || 1);

  const [grantsResult, vocabResult] = await Promise.all([
    fetchGrants(session.accessToken, session.tenantId, page, PAGE_LIMIT),
    fetchVocabulary(session.accessToken, session.tenantId),
  ]);

  const grants = grantsResult.ok ? (grantsResult.data.grants ?? []) : [];
  const total = grantsResult.ok ? (grantsResult.data.total ?? 0) : 0;
  const vocabulary = vocabResult.ok ? (vocabResult.data.scopes ?? []) : [];
  const scopes = vocabulary.map((s) => s.scope);
  const scopeOptions = vocabulary.map(toScopeOption);
  const error = !grantsResult.ok
    ? grantsResult.message
    : !vocabResult.ok
      ? 'Failed to load available scopes. Grant creation may be unavailable.'
      : null;

  // With PAGE_LIMIT=50, the ids are safely under the backend’s 100-ID cap.
  const { patAttribution, userAttribution, sourceAttribution } = await loadGrantAttribution(
    session.accessToken,
    grants,
  );

  return (
    <GrantsTab
      initialGrants={grants}
      availableScopes={scopes}
      scopeOptions={scopeOptions}
      patAttribution={patAttribution}
      userAttribution={userAttribution}
      sourceAttribution={sourceAttribution}
      initialError={error}
      page={page}
      limit={PAGE_LIMIT}
      total={total}
    />
  );
}
