// RSC — fetches the first page of inference logs and PATs server-side so the
// page renders with real data. The co-located loading.tsx shows a skeleton
// while this fetch completes.

import { getSession, isSessionValid } from '@keelgate/server/session';
import { fetchUsageFromGateway } from '../_services/usage-server';
import { listPATsFromIdentity } from '../_services/tokens-server';
import { listAgentNames } from '../_services/agent-names-server';
import { chosenResults, resultFilter } from '../_components/log-words';
import { LogsTabShell } from '../_components/logs-tab-shell';

export default async function LogsPage({
  searchParams,
}: {
  searchParams: Promise<{ key?: string; agent?: string; status?: string | string[] }>;
}) {
  const { key, agent, status: asked = '' } = await searchParams;
  const status = resultFilter(chosenResults(String(asked)));
  const session = await getSession();

  if (!isSessionValid(session)) {
    return (
      <LogsTabShell
        selectedKeyId={key}
        selectedAgent={agent}
        selectedStatus={status}
        initialRecords={[]}
        initialHasNextPage={false}
        initialNextCursor={null}
        initialPats={[]}
        initialError="Session expired. Please sign in again."
      />
    );
  }

  const [usageResult, patsResult, agents] = await Promise.all([
    fetchUsageFromGateway(session.accessToken, {
      scope: 'tenant',
      tokenId: key,
      agentSlug: agent,
      status,
    }),
    listPATsFromIdentity(session.accessToken),
    listAgentNames(session.accessToken, session.tenantId),
  ]);

  const initialRecords = usageResult.ok ? usageResult.records : [];
  const initialHasNextPage = usageResult.ok ? usageResult.hasNextPage : false;
  const initialNextCursor = usageResult.ok ? usageResult.nextCursor : null;
  const initialPats = patsResult.ok ? patsResult.tokens : [];
  const initialError = usageResult.ok ? null : usageResult.message;

  return (
    <LogsTabShell
      selectedKeyId={key}
      initialRecords={initialRecords}
      initialHasNextPage={initialHasNextPage}
      initialNextCursor={initialNextCursor}
      initialPats={initialPats}
      initialError={initialError}
      initialScope={usageResult.ok ? usageResult.scope : 'personal'}
      selectedAgent={agent}
      selectedStatus={status}
      agents={agents}
    />
  );
}
