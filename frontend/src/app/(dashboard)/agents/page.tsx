// RSC: fetches agent types, run stats and the default window's insights in parallel server-side so
// the page renders with real data immediately. The insights are optional: when they cannot be had,
// the page renders without them.

import { cookies } from 'next/headers';
import { getSession, isSessionValid } from '@keelgate/server/session';
import { timeZoneOf } from '@keelgate/lib/time-zone';
import { fetchAgentsFromBFF } from './_services/agents-server';
import { loadInsights } from './_services/agents-insights-server';
import { AgentsShell } from './_components/agents-shell';
import { DEFAULT_PERIOD } from './_lib/spend';
import { toAgentListRow } from './_types';

export default async function AgentsPage() {
  const session = await getSession();
  const timeZone = timeZoneOf(await cookies());
  const [result, insights] = isSessionValid(session)
    ? await Promise.all([
        fetchAgentsFromBFF(session.accessToken, session.tenantId, timeZone),
        loadInsights(session.accessToken, DEFAULT_PERIOD, timeZone),
      ])
    : [null, null];

  return (
    // The figures are held from the first render, so another time zone starts the page anew.
    <AgentsShell
      key={timeZone}
      initialAgentTypes={result?.agentTypes.ok ? result.agentTypes.data.map(toAgentListRow) : []}
      initialRunStats={result?.runStats ?? null}
      initialError={result && !result.agentTypes.ok ? result.agentTypes.message : null}
      initialInsights={insights?.ok ? insights.data : null}
    />
  );
}
