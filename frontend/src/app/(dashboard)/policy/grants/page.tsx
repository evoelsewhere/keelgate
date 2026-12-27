import { redirect } from 'next/navigation';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { getSession, isSessionValid } from '@keelgate/server/session';
import { loadErrorMessage } from '@keelgate/lib/load-error';
import { toScopeOption } from '@keelgate/components/scope-option';
import { fetchGrants, fetchStats, fetchVocabulary } from '../_services/policy-server';
import { loadGrantAttribution } from '../_services/grant-attribution';
import { GrantsTab } from '../_components/grants-tab';
import { TYPE_FILTERS } from '../_utils/grant-words';

const PAGE_LIMIT = 50;

interface Props {
  searchParams: Promise<{ page?: string; type?: string }>;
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

  const params = await searchParams;
  const page = Math.max(1, parseInt(params.page ?? '1', 10) || 1);
  const type = TYPE_FILTERS.find((f) => f.value === params.type)?.value;

  const [grantsResult, vocabResult, statsResult] = await Promise.all([
    fetchGrants(session.accessToken, session.tenantId, page, PAGE_LIMIT, type),
    fetchVocabulary(session.accessToken, session.tenantId),
    fetchStats(session.accessToken, session.tenantId),
  ]);

  const grants = grantsResult.ok ? (grantsResult.data.grants ?? []) : [];
  const total = grantsResult.ok ? (grantsResult.data.total ?? 0) : 0;
  // Revoking the last grant of the last page, or an old link, asks for a page that is not there.
  const lastPage = Math.max(1, Math.ceil(total / PAGE_LIMIT));
  if (grantsResult.ok && page > lastPage) {
    const query = new URLSearchParams({
      ...(type && { type }),
      ...(lastPage > 1 && { page: String(lastPage) }),
    }).toString();
    redirect(query ? `${APP_ROUTES.policy.grants}?${query}` : APP_ROUTES.policy.grants);
  }
  const vocabulary = vocabResult.ok ? (vocabResult.data.scopes ?? []) : [];

  // With PAGE_LIMIT=50, the ids are safely under the backend’s 100-ID cap.
  const { patAttribution, userAttribution, sourceAttribution } = await loadGrantAttribution(
    session.accessToken,
    grants,
  );

  return (
    <GrantsTab
      initialGrants={grants}
      availableScopes={vocabulary.map((s) => s.scope)}
      scopeOptions={vocabulary.map(toScopeOption)}
      patAttribution={patAttribution}
      userAttribution={userAttribution}
      sourceAttribution={sourceAttribution}
      initialError={grantsResult.ok ? null : loadErrorMessage(grantsResult.status, 'grants')}
      scopesError={
        vocabResult.ok ? null : loadErrorMessage(vocabResult.status, 'the scope vocabulary')
      }
      page={page}
      limit={PAGE_LIMIT}
      total={total}
      type={type}
      counts={statsResult.ok ? statsResult.data.grants.by_principal_type : undefined}
    />
  );
}
