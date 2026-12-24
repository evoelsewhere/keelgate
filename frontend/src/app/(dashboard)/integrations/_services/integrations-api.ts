// Client-side fetch helpers for the /api/integrations BFF routes. Never calls a backend service directly.

import { readIntegrationsList } from '@keelgate/components';
import { ApiRoute } from '@keelgate/lib/routing/api-routes';
import type {
  GithubSetupExchange,
  GithubSetupFinish,
  FormProvider,
  GithubSetupStart,
  Integration,
  IntegrationCredentialsUpdate,
  IntegrationMembersResponse,
  IntegrationSetupsResponse,
  IntegrationUpdate,
  ProviderSetup,
  ProviderSetupFinish,
  ProviderSetupForm,
  WebhookSource,
} from '@keelgate/shared/api';
import type { IntegrationsList, LoadError, MembersQuery } from '../_types';

export type FetchResult<T> = { data: T; error: null } | { data: null; error: LoadError };

/** Never throws; an aborted request returns an error the caller ignores. */
async function getData<T>(url: string, signal?: AbortSignal): Promise<FetchResult<T>> {
  try {
    const res = await fetch(url, { cache: 'no-store', signal });
    const body = (await res.json().catch(() => ({}))) as { data?: T };
    if (res.ok && body.data) return { data: body.data, error: null };
    return { data: null, error: { status: res.status } };
  } catch {
    return { data: null, error: { status: 0 } };
  }
}

/**
 * The list has no name; the arguments keep the shape `useLoad` calls. It shares its request with
 * the Integration marks on the same page, so it is not aborted.
 */
export async function fetchIntegrations(): Promise<FetchResult<IntegrationsList>> {
  const { ok, status, body } = await readIntegrationsList();
  const data = (body as { data?: IntegrationsList }).data;
  if (ok && data) return { data, error: null };
  return { data: null, error: { status } };
}

export function fetchIntegration(
  name: string,
  signal: AbortSignal,
): Promise<FetchResult<Integration>> {
  return getData(ApiRoute.integrations.detail(name), signal);
}

/** One page of the People table. */
export function fetchIntegrationMembers(
  name: string,
  query: MembersQuery,
  signal?: AbortSignal,
): Promise<FetchResult<IntegrationMembersResponse>> {
  return getData(ApiRoute.integrations.members(name, query), signal);
}

/** Which value of a form the provider check refused, and why. */
export interface Refusal {
  field: string;
  reason: string;
  scopes?: string[];
}

export interface RequestFailure {
  ok: false;
  status: number;
  code: string;
  message: string;
  /** Set when one value of a form was refused. */
  refusal?: Refusal;
}

export type RequestResult<T> = { ok: true; data: T } | RequestFailure;

const MESSAGES: Record<string, string> = {
  api_authoring_disabled: 'Integrations in this organization are managed in files.',
  github_unreachable: 'GitHub did not answer. Try again in a moment.',
};

/** The bodies' credential fields, which are removed from any error text before it is shown. */
const SECRET_FIELDS = ['private_key', 'webhook_secret', 'comment_token', 'token', 'client_secret'];

/** The server writes its messages as Go errors, in lower case. A field name stays as it is. */
function sentence(message: string): string {
  return /^[a-z]+\s/.test(message) ? message.charAt(0).toUpperCase() + message.slice(1) : message;
}

/** A change. Some bodies carry a credential, which goes only into the request body. */
async function send<T>(method: string, url: string, body?: object): Promise<RequestResult<T>> {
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
    return { ok: false, status: 0, code: '', message: 'The server was not reached. Try again.' };
  }
  if (res.status === 204) return { ok: true, data: undefined as T };
  const payload = (await res.json().catch(() => null)) as {
    data?: T;
    code?: string;
    message?: string;
    details?: Partial<Refusal>;
  } | null;
  if (res.ok && payload?.data !== undefined) return { ok: true, data: payload.data };

  const code = payload?.code ?? '';
  let message =
    MESSAGES[code] ?? sentence(payload?.message || `Request failed (${res.status}). Try again.`);
  for (const [field, value] of Object.entries(body ?? {})) {
    if (SECRET_FIELDS.includes(field) && typeof value === 'string' && value) {
      message = message.split(value).join('[redacted]');
    }
  }
  const { field, reason, scopes } = payload?.details ?? {};
  const refusal =
    code === 'integration_check_failed' && field && reason
      ? { field, reason, ...(scopes && { scopes }) }
      : undefined;
  return { ok: false, status: res.status, code, message, ...(refusal && { refusal }) };
}

export function fetchIntegrationSetups(
  signal?: AbortSignal,
): Promise<FetchResult<IntegrationSetupsResponse>> {
  return getData(ApiRoute.integrations.setups(), signal);
}

export const startGithubSetup = (body: { name: string; organization: string }) =>
  send<GithubSetupStart>('POST', ApiRoute.integrations.startGithubSetup(), body);

export const startProviderSetup = (provider: FormProvider, body: { name: string }) =>
  send<ProviderSetup>('POST', ApiRoute.integrations.startSetup(provider), body);

export const finishProviderSetup = (provider: FormProvider, id: string, body: ProviderSetupForm) =>
  send<ProviderSetupFinish>('POST', ApiRoute.integrations.finishSetup(provider, id), body);

/** The tenant's webhook sources. Reading them needs `triggers:read`. */
export function fetchWebhookSources(signal?: AbortSignal): Promise<FetchResult<WebhookSource[]>> {
  return getData(ApiRoute.triggerSources.list(), signal);
}

export const exchangeGithubSetup = (body: { state: string; code: string }) =>
  send<GithubSetupExchange>('POST', ApiRoute.integrations.exchangeGithubSetup(), body);

export const finishGithubSetup = (id: string) =>
  send<GithubSetupFinish>('POST', ApiRoute.integrations.finishGithubSetup(id));

export const cancelIntegrationSetup = (id: string) =>
  send<undefined>('DELETE', ApiRoute.integrations.setup(id));

export const updateIntegration = (name: string, body: IntegrationUpdate) =>
  send<Integration>('PUT', ApiRoute.integrations.detail(name), body);

export const replaceIntegrationCredentials = (name: string, body: IntegrationCredentialsUpdate) =>
  send<Integration>('PUT', ApiRoute.integrations.credentials(name), body);

export const disconnectIntegration = (name: string) =>
  send<undefined>('DELETE', ApiRoute.integrations.detail(name));
