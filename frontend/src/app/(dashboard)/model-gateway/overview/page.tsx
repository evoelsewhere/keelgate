import { getSession, isSessionValid } from '@keelgate/server/session';
import { fetchAnalyticsFromGateway } from '../_services/analytics-server';
import { fetchModelsFromGateway } from '../_services/models-server';
import { fetchUsageFromGateway } from '../_services/usage-server';
import { OverviewTab } from '../_components/overview-tab';
import { ScopeGuard } from '../../_components';

export default async function OverviewPage() {
  const session = await getSession();

  if (!isSessionValid(session)) {
    return (
      <ScopeGuard scope="platform:analytics:read">
        <OverviewTab models={[]} data={null} recentRecords={[]} />
      </ScopeGuard>
    );
  }

  // Thirty days for the charts and the spend per model; seven for the week the strip covers,
  // with its latency and share from cache. One failing leaves the other on the page.
  const [analyticsResult, weekResult, modelsResult, usageResult] = await Promise.all([
    fetchAnalyticsFromGateway(session.accessToken, { days: 30, granularity: 'daily' }),
    fetchAnalyticsFromGateway(session.accessToken, { days: 7, granularity: 'daily' }),
    fetchModelsFromGateway(session.accessToken),
    fetchUsageFromGateway(session.accessToken, { scope: 'tenant', limit: 8 }),
  ]);

  return (
    <ScopeGuard scope="platform:analytics:read">
      <OverviewTab
        models={modelsResult.ok ? modelsResult.models : []}
        data={
          analyticsResult.ok || weekResult.ok
            ? {
                month: analyticsResult.ok
                  ? {
                      buckets: analyticsResult.data.buckets,
                      costByModel: analyticsResult.data.cost_by_model,
                    }
                  : null,
                week: weekResult.ok
                  ? { buckets: weekResult.data.buckets, kpis: weekResult.data.kpis }
                  : null,
              }
            : null
        }
        recentRecords={usageResult.ok ? usageResult.records : []}
      />
    </ScopeGuard>
  );
}
