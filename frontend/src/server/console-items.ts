/**
 * keelgate-agents' lists and writes of connections, MCP servers and OAuth
 * clients, and the tool gateway's test of an MCP server. Server side only.
 *
 * Write bodies can carry a credential. Nothing here logs a body or an error
 * object, and a failure to reach a service answers with fixed text.
 */
import 'server-only';

import { NextResponse } from 'next/server';
import type {
  ConnectionItem,
  McpServerItem,
  OAuthClientItem,
} from '@keelgate/shared/console-items';
import { agentsClient } from './agents-client';
import { config } from './config';

/** The tool gateway gives a server 10 seconds, so the BFF waits longer than that. */
const TEST_TIMEOUT_MS = 15_000;
const WRITE_TIMEOUT_MS = 15_000;

export interface ItemList<T> {
  items: T[];
  /** False when the tenant takes its changes from files. */
  apiAuthoring: boolean;
}

async function list<T>(accessToken: string, path: string, key: string): Promise<ItemList<T>> {
  const body = await agentsClient(accessToken).get<Record<string, unknown>>(path);
  return {
    items: (body?.[key] as T[] | undefined) ?? [],
    apiAuthoring: body?.api_authoring !== false,
  };
}

export const listConnectionItems = (accessToken: string) =>
  list<ConnectionItem>(accessToken, '/api/v1/connections', 'connections');

export const listMcpServerItems = (accessToken: string) =>
  list<McpServerItem>(accessToken, '/api/v1/mcp-servers', 'mcp_servers');

export const listOAuthClientItems = (accessToken: string) =>
  list<OAuthClientItem>(accessToken, '/api/v1/oauth-clients', 'oauth_clients');

interface Forward {
  accessToken: string;
  method: 'POST' | 'PATCH' | 'DELETE';
  body?: Record<string, unknown>;
}

const refuse = (status: number, code: string, message: string) =>
  NextResponse.json({ code, message }, { status });

/**
 * Sends one request and answers with what the service said, its error `details`
 * included: a refused delete names the agents there.
 */
async function forward(url: string, { accessToken, method, body }: Forward, timeoutMs: number) {
  try {
    const res = await fetch(url, {
      method,
      cache: 'no-store',
      signal: AbortSignal.timeout(timeoutMs),
      headers: {
        Authorization: `Bearer ${accessToken}`,
        ...(body && { 'Content-Type': 'application/json' }),
      },
      ...(body && { body: JSON.stringify(body) }),
    });
    if (res.status === 204) return new NextResponse(null, { status: 204 });
    if (res.status >= 500 && res.status !== 503) {
      return refuse(502, 'upstream_error', 'The service did not answer. Try again.');
    }
    return NextResponse.json(await res.json(), { status: res.status });
  } catch {
    return refuse(502, 'upstream_error', 'The service did not answer. Try again.');
  }
}

export const forwardItem = (path: string, request: Forward) =>
  forward(`${config.keelgateAgentsUrl}${path}`, request, WRITE_TIMEOUT_MS);

export const forwardMcpTest = (accessToken: string, body: Record<string, unknown>) =>
  forward(
    `${config.toolGatewayUrl}/v1/mcp/servers/test`,
    { accessToken, method: 'POST', body },
    TEST_TIMEOUT_MS,
  );
