/**
 * The browser's writes of connections, MCP servers and OAuth clients, through the BFF.
 *
 * Some bodies carry a credential. It goes only into the request body: never into
 * a URL, and it is removed from any error text before that text is shown.
 */
import { ApiRoute, type ConsoleItemKind } from '@keelgate/lib/routing/api-routes';
import type { McpTestResult } from '@keelgate/shared/console-items';

/** An agent that keeps an item from being deleted. */
export interface UsingAgent {
  id: string;
  name: string;
  slug: string;
}

export interface ItemFailure {
  ok: false;
  status: number;
  code: string;
  message: string;
  /** Set for `in_use`: the agents the person may see, and how many others. */
  agents: UsingAgent[];
  others: number;
}

export type ItemResult<T> = { ok: true; data: T } | ItemFailure;

const MESSAGES: Record<string, string> = {
  api_authoring_disabled: 'This organization is managed in files.',
  managed_by_resource: 'This item is managed in files.',
  credential_required:
    'Enter the credential again. A stored credential is only sent to the address it was saved with.',
  client_id_taken: 'This client id is taken. Choose another.',
  in_use: 'Agents use it. Detach it from them, then delete it.',
};

/** The server writes its messages as Go errors, in lower case. A field name stays as it is. */
function sentence(message: string): string {
  const text = /^[a-z]+\s/.test(message)
    ? message.charAt(0).toUpperCase() + message.slice(1)
    : message;
  return /[.!?]$/.test(text) ? text : `${text}.`;
}

/** Every credential a body holds, so that none is shown back. */
function secretsOf(body: Record<string, unknown> | undefined): string[] {
  const headers = (body?.auth_headers ?? []) as { value?: unknown }[];
  return [body?.credential, ...headers.map((h) => h.value)].filter(
    (v): v is string => typeof v === 'string' && v !== '',
  );
}

async function send<T>(
  method: string,
  url: string,
  body?: Record<string, unknown>,
): Promise<ItemResult<T>> {
  const failed = (status: number, code: string, message: string): ItemFailure => ({
    ok: false,
    status,
    code,
    message,
    agents: [],
    others: 0,
  });
  let res: Response;
  try {
    res = await fetch(url, {
      method,
      cache: 'no-store',
      ...(body && {
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(body),
      }),
    });
  } catch {
    return failed(0, '', 'The server was not reached. Try again.');
  }
  if (res.status === 204) return { ok: true, data: undefined as T };
  const payload = (await res.json().catch(() => null)) as {
    code?: string;
    message?: string;
    details?: { agents?: UsingAgent[]; others?: number };
  } | null;
  if (res.ok && payload) return { ok: true, data: payload as T };

  const code = payload?.code ?? '';
  let message =
    MESSAGES[code] ??
    (payload?.message ? sentence(payload.message) : `Request failed (${res.status}). Try again.`);
  for (const secret of secretsOf(body)) message = message.split(secret).join('[redacted]');
  return {
    ...failed(res.status, code, message),
    agents: payload?.details?.agents ?? [],
    others: payload?.details?.others ?? 0,
  };
}

export const createItem = <T>(kind: ConsoleItemKind, body: Record<string, unknown>) =>
  send<T>('POST', ApiRoute.consoleItems.create(kind), body);

export const changeItem = <T>(kind: ConsoleItemKind, name: string, body: Record<string, unknown>) =>
  send<T>('PATCH', ApiRoute.consoleItems.item(kind, name), body);

export const deleteItem = (kind: ConsoleItemKind, name: string) =>
  send<undefined>('DELETE', ApiRoute.consoleItems.item(kind, name));

export const testMcpServer = (body: Record<string, unknown>) =>
  send<McpTestResult>('POST', ApiRoute.consoleItems.testMcpServer(), body);
