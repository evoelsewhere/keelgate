import { getSession, isSessionValid } from '@keelgate/server/session';
import {
  fetchAllGrants,
  fetchRoutes,
  fetchStats,
  fetchVocabulary,
} from '../_services/policy-server';
import { loadGrantAttribution } from '../_services/grant-attribution';
import { OverviewTab, type RecentGrants } from '../_components/overview-tab';
import { ApplicationsTab } from '../_components/applications-tab';
import { loadApplications } from '../_services/applications';
import type { Grant } from '../_types';

const RECENT = 5;

async function loadRecent(accessToken: string, grants: Grant[]): Promise<RecentGrants> {
  const newest = grants
    .toSorted((a, b) => new Date(b.created_at).getTime() - new Date(a.created_at).getTime())
    .slice(0, RECENT);
  return { grants: newest, ...(await loadGrantAttribution(accessToken, newest)) };
}

export default async function PolicyOverviewPage() {
  const session = await getSession();
  if (!isSessionValid(session)) {
    return <OverviewTab stats={null} recent={null} vocabulary={null} routes={null} />;
  }

  const [applications, statsResult, grantsResult, vocabResult, routesResult] = await Promise.all([
    loadApplications(session.accessToken),
    fetchStats(session.accessToken, session.tenantId),
    fetchAllGrants(session.accessToken, session.tenantId),
    fetchVocabulary(session.accessToken, session.tenantId),
    fetchRoutes(session.accessToken),
  ]);

  return (
    <OverviewTab
      applications={<ApplicationsTab {...applications} />}
      stats={statsResult.ok ? statsResult.data : null}
      recent={grantsResult.ok ? await loadRecent(session.accessToken, grantsResult.data) : null}
      vocabulary={vocabResult.ok ? (vocabResult.data.scopes ?? []) : null}
      routes={routesResult.ok ? (routesResult.data.registrations ?? []) : null}
    />
  );
}
