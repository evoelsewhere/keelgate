import 'server-only';

import { config } from '@keelgate/server/config';
import { agentsClient } from '@keelgate/server/agents-client';
import type { AgentInsightsResponse } from '@keelgate/shared/api';
import type { Period } from '../_lib/spend';

/** `period`, and the time zone whose days it counts where the caller's is known. */
export function windowQuery(period: Period, timeZone: string | undefined): string {
  return new URLSearchParams({ period, ...(timeZone && { time_zone: timeZone }) }).toString();
}

// The BFF composes gateway usage and budgets with keelgate-agents run outcomes, each under the caller's token.

export type InsightsResult =
  { ok: true; data: AgentInsightsResponse } | { ok: false; status: number };

/** The tenant's agent insights, or the insights of one agent when `slug` is set. */
export async function fetchGatewayInsights(
  accessToken: string,
  period: Period,
  timeZone: string | undefined,
  slug?: string,
): Promise<InsightsResult> {
  const path = slug ? `agent-type/${encodeURIComponent(slug)}` : 'agent-insights';
  try {
    const res = await fetch(
      `${config.inferenceGatewayUrl}/usage/${path}?${windowQuery(period, timeZone)}`,
      {
        headers: { Authorization: `Bearer ${accessToken}` },
        cache: 'no-store',
        signal: AbortSignal.timeout(10_000),
      },
    );
    if (!res.ok) return { ok: false, status: res.status };
    return { ok: true, data: (await res.json()) as AgentInsightsResponse };
  } catch (err) {
    console.error('[loadInsights] inference gateway request failed', err);
    const isTimeout = err instanceof DOMException && err.name === 'TimeoutError';
    return { ok: false, status: isTimeout ? 504 : 502 };
  }
}

/** Gateway rollups plus run outcomes, fetched together. Outcomes are optional. */
export async function loadInsights(
  accessToken: string,
  period: Period,
  timeZone: string | undefined,
): Promise<InsightsResult> {
  const [usage, outcomes] = await Promise.all([
    fetchGatewayInsights(accessToken, period, timeZone),
    agentsClient(accessToken)
      .get<{ completed: number; failed: number }>(
        `/api/v1/run-outcomes?${windowQuery(period, timeZone)}`,
      )
      .catch((err: unknown) => {
        console.error('[loadInsights] run outcomes request failed', err);
        return undefined;
      }),
  ]);
  if (!usage.ok) return usage;
  return { ok: true, data: { ...usage.data, ...(outcomes ? { outcomes } : {}) } };
}
