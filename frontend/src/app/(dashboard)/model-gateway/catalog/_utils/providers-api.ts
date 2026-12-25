/**
 * The browser's calls to the provider routes of the BFF.
 *
 * Some bodies carry a credential. It goes only into the request body: never into
 * a URL, and it is removed from any error text before that text is shown.
 */
import type {
  ProviderModel as ApiProviderModel,
  ProviderStatusWire,
  VirtualModel as ApiVirtualModel,
} from '../../_services/catalog-server';
import type { ProviderPreset, TestResult } from './providers';
import { secretsOf } from './cloud-providers';
import type {
  AzureSettings,
  BedrockSettings,
  ProviderHeader,
  VertexAISettings,
} from '../../_services/catalog-server';

export interface RequestFailure {
  ok: false;
  status: number;
  code: string;
  message: string;
  /** The virtual models that route to a provider that cannot be deleted. */
  virtualModels: string[];
}

export type RequestResult<T> = { ok: true; data: T } | RequestFailure;

const MESSAGES: Record<string, string> = {
  api_authoring_disabled: 'Providers on this platform are managed in files.',
  managed_by_resource: 'This provider is managed in files.',
  version_conflict:
    'Someone else changed this provider. Close this dialog and open it again to see the change.',
  credential_required:
    'Enter the API key again. A stored key is only sent to the address it was saved with.',
};

async function send<T>(
  method: string,
  url: string,
  body?: Record<string, unknown>,
): Promise<RequestResult<T>> {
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
    return { ok: false, status: 0, code: '', message: 'Network error', virtualModels: [] };
  }
  if (res.status === 204) return { ok: true, data: undefined as T };
  const payload = (await res.json().catch(() => null)) as {
    code?: string;
    message?: string;
    details?: { virtual_models?: string[] };
  } | null;
  if (res.ok && payload) return { ok: true, data: payload as T };

  const code = payload?.code ?? '';
  let message = MESSAGES[code] ?? (payload?.message || `Request failed (${res.status})`);
  for (const secret of secretsOf(body)) message = message.split(secret).join('[redacted]');
  return {
    ok: false,
    status: res.status,
    code,
    message,
    virtualModels: payload?.details?.virtual_models ?? [],
  };
}

const named = (name: string) => `/api/catalog/providers/${encodeURIComponent(name)}`;

/** The credential of a preset: one of these is sent. */
export interface CredentialBody {
  api_key?: string;
  aws_key?: { access_key_id: string; secret_access_key: string };
  service_account_key?: string;
}

/** The settings of a preset: the block of its preset, or the extra headers. */
export interface SettingsBody {
  bedrock?: BedrockSettings;
  vertexai?: VertexAISettings;
  azure?: AzureSettings;
  headers?: ProviderHeader[];
}

/** What the console connects a new provider with. */
export interface ConnectionBody {
  preset: ProviderPreset;
  api_key?: string;
  bedrock?: BedrockSettings;
  azure?: AzureSettings;
  base_url?: string;
  apis?: string[];
  headers?: ProviderHeader[];
}

export interface CreateProviderBody extends Record<string, unknown>, ConnectionBody {
  name: string;
  display_name?: string;
  models?: string[];
  decision_models?: string[];
}

export interface UpdateProviderBody extends Record<string, unknown>, CredentialBody, SettingsBody {
  version: number;
  display_name: string;
  enabled: boolean;
  models: string[];
  base_url?: string;
  apis?: string[];
  decision_models?: string[];
}

export const listProviders = () =>
  send<{ data: ProviderStatusWire[]; api_authoring?: boolean }>('GET', '/api/catalog/providers');

export const listProviderModels = () =>
  send<{ data: ApiProviderModel[] }>('GET', '/api/catalog/provider-models');

export const createProvider = (body: CreateProviderBody) =>
  send<{ data: ProviderStatusWire }>('POST', '/api/catalog/providers', body);

export const updateProvider = (resource: string, body: UpdateProviderBody) =>
  send<{ data: ProviderStatusWire }>('PUT', named(resource), body);

export const replaceProviderCredential = (resource: string, credential: CredentialBody) =>
  send<{ data: ProviderStatusWire }>('PUT', `${named(resource)}/credential`, { ...credential });

export const deleteProvider = (resource: string) => send<undefined>('DELETE', named(resource));

export const testNewProvider = (body: ConnectionBody) =>
  send<{ data: TestResult }>('POST', '/api/catalog/provider-test', { ...body });

/** Tests a saved provider, with its stored credential unless a new one is given. */
export const testSavedProvider = (resource: string, credential: CredentialBody = {}) =>
  send<{ data: TestResult }>('POST', `${named(resource)}/test`, { ...credential });

/** The limits an admin sets of a model, in tokens. Null goes back to the known one. */
export interface ModelLimits {
  context_window: number | null;
  max_output_tokens: number | null;
}

export const changeProviderModel = (provider: string, modelId: string, limits: ModelLimits) =>
  send<undefined>(
    'PUT',
    `/api/catalog/provider-models/${encodeURIComponent(provider)}/${encodeURIComponent(modelId)}`,
    { ...limits },
  );

export const createVirtualModel = (body: Record<string, unknown>) =>
  send<{ data: ApiVirtualModel }>('POST', '/api/catalog/virtual-models', body);
