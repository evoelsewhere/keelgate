/**
 * Writes to keelgate-agents whose refusals carry details the form needs: which field, which
 * question, which environments. Server-side only. No body is logged: it may carry a password.
 */
import 'server-only';

import { NextResponse } from 'next/server';
import { config } from '@keelgate/server/config';
import { ApiError } from '@keelgate/server/api-error';

/** The details of a refusal that may reach the browser. */
const SHOWN_DETAILS = [
  'field',
  'reason',
  'environments',
  'errors',
  'missing_scopes',
  'verdict',
  'agents',
  'url',
];

interface AgentsRequest {
  method?: string;
  body?: unknown;
  timeoutMs?: number;
}

export const agentsRequest = <T>(path: string, accessToken: string, request?: AgentsRequest) =>
  serviceRequest<T>(`${config.keelgateAgentsUrl}${path}`, accessToken, request);

/** The same for another service of the platform, by its whole address. */
export async function serviceRequest<T>(
  url: string,
  accessToken: string,
  { method = 'GET', body, timeoutMs = 10_000 }: AgentsRequest = {},
): Promise<T | undefined> {
  const response = await fetch(url, {
    method,
    headers: {
      ...(body !== undefined && { 'Content-Type': 'application/json' }),
      Accept: 'application/json',
      Authorization: `Bearer ${accessToken}`,
    },
    ...(body !== undefined && { body: JSON.stringify(body) }),
    cache: 'no-store',
    signal: AbortSignal.timeout(timeoutMs),
  });
  if (!response.ok) {
    const err = (await response.json().catch(() => ({}))) as {
      code?: string;
      message?: string;
      details?: Record<string, unknown>;
    };
    throw new ApiError(
      response.status,
      err.code ?? 'UNKNOWN',
      err.message ?? response.statusText,
      err.details,
    );
  }
  if (response.status === 204) return undefined;
  return (await response.json()) as T;
}

/** The upstream's refusal with the details a form places at its fields. Rethrows anything else. */
export function refusal(err: unknown): NextResponse {
  if (!(err instanceof ApiError)) throw err;
  const details = Object.fromEntries(
    Object.entries(err.details ?? {}).filter(([key]) => SHOWN_DETAILS.includes(key)),
  );
  return NextResponse.json(
    { code: err.code, message: err.message, ...(Object.keys(details).length && { details }) },
    { status: err.status },
  );
}
