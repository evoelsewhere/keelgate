// RSC: fetches agent types, run stats and the default window's insights in parallel server-side so
// the page renders with real data immediately. The insights are optional: when they cannot be had,
// the page renders without them.

import { getSession, isSessionValid } from '@keelgate/server/session';
import { fetchAgentsFromBFF } from './_services/agents-server';
import { loadInsights } from './_services/agents-insights-server';
import { AgentsShell } from './_components/agents-shell';
import { DEFAULT_PERIOD } from './_lib/spend';
import { toAgentListRow } from './_types';

export default async function AgentsPage() {
  const session = await getSession();
  const [result, insights] = isSessionValid(session)
    ? await Promise.all([
        fetchAgentsFromBFF(session.accessToken, session.tenantId),
        loadInsights(session.accessToken, DEFAULT_PERIOD),
      ])
    : [null, null];

  return (
    <AgentsShell
      initialAgentTypes={result?.agentTypes.ok ? result.agentTypes.data.map(toAgentListRow) : []}
      initialRunStats={result?.runStats ?? null}
      initialError={result && !result.agentTypes.ok ? result.agentTypes.message : null}
      initialInsights={insights?.ok ? insights.data : null}
    />
  );
}
