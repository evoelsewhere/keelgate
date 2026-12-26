/**
 * keelgate-agents HTTP client — server-side only.
 *
 * Wraps fetch with base URL resolution, bearer token forwarding, and a
 * unified error type matching the Go backend's error envelope.
 * Import only from API route handlers or Server Components.
 */
import 'server-only';

import { config } from './config';
import { ApiError } from './client';
import { openSse } from './sse-proxy';
import type {
  AgentGradersResponse,
  AgentInsightsPeriod,
  AgentRunStats,
  EffectiveAccess,
  EffectiveAccessPreviewRequest,
  GraderDetail,
  QueuedRun,
  RunActivity,
  RunFailures,
  RuntimeCapacity,
  TicketPage,
  TicketTime,
  RunGradesResponse,
  RunLinkChainResponse,
  RunsPage,
  SkillUsageResponse,
} from '@keelgate/shared/api';
import { segment } from '@keelgate/server/path-segment';

// ---------------------------------------------------------------------------
// Core fetch helper
// ---------------------------------------------------------------------------

const UPSTREAM_TIMEOUT_MS = 10_000;

async function request<T>(
  path: string,
  accessToken: string,
  options: { method?: string; body?: unknown; signal?: AbortSignal; timeoutMs?: number } = {},
): Promise<T | undefined> {
  const { method = 'GET', body, signal, timeoutMs = UPSTREAM_TIMEOUT_MS } = options;
  const timeout = AbortSignal.timeout(timeoutMs);
  const url = `${config.keelgateAgentsUrl}/${path.replace(/^\//, '')}`;

  const response = await fetch(url, {
    method,
    headers: {
      ...(body !== undefined ? { 'Content-Type': 'application/json' } : {}),
      Accept: 'application/json',
      Authorization: `Bearer ${accessToken}`,
    },
    body: body !== undefined ? JSON.stringify(body) : undefined,
    cache: 'no-store',
    signal: signal ? AbortSignal.any([timeout, signal]) : timeout,
  });

  if (!response.ok) {
    const errJson = await response.json().catch(() => ({}));
    const err = errJson as { code?: string; message?: string; details?: Record<string, unknown> };
    throw new ApiError(
      response.status,
      err.code ?? 'UNKNOWN',
      err.message ?? response.statusText,
      err.details,
    );
  }

  if (response.status === 204 || response.headers.get('Content-Length') === '0') {
    return undefined;
  }

  return (await response.json()) as T;
}

// ---------------------------------------------------------------------------
// Public API surface
// ---------------------------------------------------------------------------

export function agentsClient(accessToken: string) {
  return {
    get: <T>(path: string, signal?: AbortSignal) =>
      request<T>(path, accessToken, { ...(signal && { signal }) }),
    post: <T>(path: string, body: unknown, timeoutMs?: number) =>
      request<T>(path, accessToken, {
        method: 'POST',
        body,
        ...(timeoutMs !== undefined && { timeoutMs }),
      }),
    put: <T>(path: string, body: unknown, timeoutMs?: number) =>
      request<T>(path, accessToken, {
        method: 'PUT',
        body,
        ...(timeoutMs !== undefined && { timeoutMs }),
      }),
    patch: <T>(path: string, body: unknown) =>
      request<T>(path, accessToken, { method: 'PATCH', body }),
    delete: <T>(path: string) => request<T>(path, accessToken, { method: 'DELETE' }),
  };
}

/**
 * Fetches the resolved effective-access view for an agent type (by UUID) from
 * keelgate-agents. Returns the union of its own egress posture, its referenced
 * environment, and connector-derived auto-egress.
 */
export async function fetchEffectiveAccess(
  accessToken: string,
  agentTypeId: string,
): Promise<EffectiveAccess | undefined> {
  return request<EffectiveAccess>(
    `/api/v1/agent-types/${segment(agentTypeId)}/effective-access`,
    accessToken,
  );
}

/**
 * Resolves the effective-access view for a *draft* (unsaved) connectivity
 * config — backs the Connectivity tab's live preview as the user edits.
 * Nothing is persisted server-side.
 */
export async function previewEffectiveAccess(
  accessToken: string,
  body: EffectiveAccessPreviewRequest,
): Promise<EffectiveAccess | undefined> {
  return request<EffectiveAccess>('/api/v1/agent-types/effective-access', accessToken, {
    method: 'POST',
    body,
  });
}

/** One page of the runs the caller may read, newest first. keelgate-agents validates the params. */
export async function listRuns(
  accessToken: string,
  params: URLSearchParams,
  signal?: AbortSignal,
): Promise<RunsPage | undefined> {
  return request<RunsPage>(`/api/v1/runs?${params.toString()}`, accessToken, { signal });
}

/** Usage of a bundle or skill across the caller's visible runs. */
export function fetchSkillUsage(accessToken: string, params: URLSearchParams, signal: AbortSignal) {
  return request<SkillUsageResponse>(`/api/v1/runs/skill-usage?${params.toString()}`, accessToken, {
    signal,
  });
}

/** Opens GET /api/v1/runs/stream. The caller passes the body through as SSE. */
export function openRunsStream(
  accessToken: string,
  params: URLSearchParams,
  lastEventId: string | null,
  signal: AbortSignal,
): Promise<Response> {
  const url = `${config.keelgateAgentsUrl}/api/v1/runs/stream?${params.toString()}`;
  return openSse(url, accessToken, lastEventId, signal);
}

/** Opens one run's event stream, resuming past `lastEventId` when one is given. */
export function openRunEventStream(
  accessToken: string,
  runId: string,
  lastEventId: string | null,
  signal: AbortSignal,
): Promise<Response> {
  const url = `${config.keelgateAgentsUrl}/api/v1/runs/${segment(runId)}/events`;
  return openSse(url, accessToken, lastEventId, signal);
}

/** The run's grade per Grader. keelgate-agents applies the run read check. */
export async function fetchRunGrades(
  accessToken: string,
  runId: string,
): Promise<RunGradesResponse | undefined> {
  return request<RunGradesResponse>(`/api/v1/runs/${segment(runId)}/grades`, accessToken);
}

/** The runs of the run's link chain the caller may read. keelgate-agents applies the run list's visibility rules. */
export async function fetchRunLinkChain(
  accessToken: string,
  runId: string,
): Promise<RunLinkChainResponse | undefined> {
  return request<RunLinkChainResponse>(`/api/v1/runs/${segment(runId)}/link-chain`, accessToken);
}

/** The agent's Graders with their standing. */
export async function fetchAgentGraders(
  accessToken: string,
  agentTypeId: string,
): Promise<AgentGradersResponse | undefined> {
  return request<AgentGradersResponse>(
    `/api/v1/agent-types/${segment(agentTypeId)}/graders`,
    accessToken,
  );
}

/** One Grader of the agent with its spec and flagged runs. */
export async function fetchAgentGrader(
  accessToken: string,
  agentTypeId: string,
  name: string,
): Promise<GraderDetail | undefined> {
  return request<GraderDetail>(
    `/api/v1/agent-types/${segment(agentTypeId)}/graders/${segment(name)}`,
    accessToken,
  );
}

/** The queued runs the caller may read, in line; only those named when any are. */
export async function fetchQueuedRuns(
  accessToken: string,
  runIds: readonly string[],
): Promise<{ runs: QueuedRun[]; total: number } | undefined> {
  const query = new URLSearchParams(runIds.map((id) => ['run_id', id])).toString();
  return request<{ runs: QueuedRun[]; total: number }>(
    `/api/v1/runs/queue${query ? `?${query}` : ''}`,
    accessToken,
  );
}

/** A page of the issues and pull requests with runs the caller may read. */
export async function fetchTickets(
  accessToken: string,
  params: { limit?: string | null; cursor?: string | null },
): Promise<TicketPage | undefined> {
  const query = new URLSearchParams();
  if (params.limit) query.set('limit', params.limit);
  if (params.cursor) query.set('cursor', params.cursor);
  return request<TicketPage>(`/api/v1/runs/tickets?${query.toString()}`, accessToken);
}

/** Where the time of a ticket went, over the runs the caller may read. */
export async function fetchTicketTime(
  accessToken: string,
  ticketId: string,
): Promise<TicketTime | undefined> {
  return request<TicketTime>(`/api/v1/runs/tickets/${segment(ticketId)}/time`, accessToken);
}

/** `period`, and the days of `timeZone` where it is known. */
const windowQuery = (period: AgentInsightsPeriod, timeZone?: string) =>
  new URLSearchParams({ period, ...(timeZone && { time_zone: timeZone }) }).toString();

/** How the runs the caller may read ended, by bucket and by agent. */
export async function fetchRunActivity(
  accessToken: string,
  period: AgentInsightsPeriod,
  timeZone?: string,
): Promise<RunActivity | undefined> {
  return request<RunActivity>(
    `/api/v1/runs/activity?${windowQuery(period, timeZone)}`,
    accessToken,
  );
}

/** Why the runs the caller may read failed. */
export async function fetchRunFailures(
  accessToken: string,
  period: AgentInsightsPeriod,
  timeZone?: string,
): Promise<RunFailures | undefined> {
  return request<RunFailures>(
    `/api/v1/runs/failures?${windowQuery(period, timeZone)}`,
    accessToken,
  );
}

/** What the host can give agents and what holds it. */
export async function fetchRuntimeCapacity(
  accessToken: string,
): Promise<RuntimeCapacity | undefined> {
  return request<RuntimeCapacity>('/api/v1/runtime-capacity', accessToken);
}

/** Run stats across every agent type whose runs the caller may read, over days of `timeZone`. */
export async function fetchTenantRunStats(
  accessToken: string,
  period: AgentInsightsPeriod,
  timeZone?: string,
): Promise<AgentRunStats | undefined> {
  const zone = timeZone ? `&time_zone=${encodeURIComponent(timeZone)}` : '';
  return request<AgentRunStats>(`/api/v1/runs/stats?period=${period}${zone}`, accessToken);
}
