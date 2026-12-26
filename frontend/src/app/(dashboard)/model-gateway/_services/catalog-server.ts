import 'server-only';

/**
 * Server-side catalog data fetching for RSC (React Server Component) initial load.
 *
 * Architecture note — RSC load vs client mutations:
 *   - Initial data (page load): fetched here using the server session token via
 *     the direct catalogFetch helper. Results are passed as props into the
 *     CatalogTab client component.
 *   - Subsequent mutations (create, update, delete, toggle): performed by client
 *     components via the Next.js API route layer at /api/catalog/*, which also
 *     holds the session token server-side. This keeps the access token out of
 *     the browser while still allowing interactive updates without a full page
 *     reload.
 *
 * If the initial load is needed at the component level (e.g. for Suspense),
 * move the fetch calls into a loader function co-located with the page.
 */

import type { ResourceSource } from '@keelgate/shared/api';
import { config } from '@keelgate/server/config';

// ── Result types ─────────────────────────────────────────────────────────────

type Ok<T> = { ok: true; data: T };
type Err = { ok: false; status: number; message: string };
type Result<T> = Ok<T> | Err;

// ── Wire types ────────────────────────────────────────────────────────────────

export interface VirtualModelRoute {
  id: string;
  provider: string;
  model_id: string;
  priority: number;
  weight: number;
  enabled: boolean;
}

export interface VirtualModelPricingWire {
  effective_input_cost_per_1m: number;
  effective_output_cost_per_1m: number;
}

export interface VirtualModel {
  id: string;
  family: string;
  name: string;
  display_name: string;
  description: string;
  strategy: string;
  enabled: boolean;
  created_at: string;
  updated_at: string;
  routes: VirtualModelRoute[];
  pricing?: VirtualModelPricingWire;
  /** "declared" when the model is declared in the configuration repository. */
  source?: ResourceSource;
  /** The repository that drives a declared item, if its resource names one. */
  repository?: string;
}

export interface ProviderModel {
  provider: string;
  model_id: string;
  display_name: string;
  family: string;
  capabilities: string[];
  aliases: string[];
  input_modalities: string[];
  output_modalities: string[];
  dialects: string[];
  /** The harnesses whose agents run on the model, by its provider. */
  harnesses?: string[];
  enabled: boolean;
  pricing?: PricingEntryWire;
  /** The limits as they are known, in tokens, and those an admin set, which count first. */
  context_window?: number;
  max_output_tokens?: number;
  override_context_window?: number;
  override_max_output_tokens?: number;
}

export interface PricingEntryWire {
  provider: string;
  model_id: string;
  synced_input_cost_per_1m: number;
  synced_output_cost_per_1m: number;
  synced_cache_read_cost_per_1m: number;
  synced_cache_write_cost_per_1m: number;
  override_input_cost_per_1m: number | null;
  override_output_cost_per_1m: number | null;
  override_cache_read_cost_per_1m: number | null;
  override_cache_write_cost_per_1m: number | null;
  effective_input_cost_per_1m: number;
  effective_output_cost_per_1m: number;
  has_override: boolean;
  last_synced_at: string; // RFC3339
}

// ── Internal fetch helper ────────────────────────────────────────────────────

async function catalogFetch<T>(
  path: string,
  accessToken: string,
  init?: RequestInit,
): Promise<Result<T>> {
  let res: Response;
  try {
    res = await fetch(`${config.inferenceGatewayUrl}/catalog${path}`, {
      ...init,
      headers: {
        Authorization: `Bearer ${accessToken}`,
        'Content-Type': 'application/json',
        ...init?.headers,
      },
      cache: 'no-store',
      signal: AbortSignal.timeout(10_000),
    });
  } catch (err) {
    const isTimeout = err instanceof DOMException && err.name === 'TimeoutError';
    console.error(`[catalogFetch] ${path}: ${isTimeout ? 'timeout' : 'network error'}`, err);
    return {
      ok: false,
      status: isTimeout ? 504 : 502,
      message: isTimeout ? 'Inference gateway timed out' : 'Failed to reach inference gateway',
    };
  }

  if (!res.ok) {
    const body = await res.text().catch(() => '');
    console.error(`[catalogFetch] ${path}: ${res.status} ${res.statusText}`);
    return { ok: false, status: res.status, message: body || res.statusText };
  }

  if (res.status === 204) {
    return { ok: true, data: undefined } as Result<T>;
  }

  try {
    const data = (await res.json()) as T;
    return { ok: true, data };
  } catch {
    console.error(`[catalogFetch] ${path}: failed to parse JSON`);
    return { ok: false, status: 502, message: 'Invalid response from inference gateway' };
  }
}

// ── Virtual models ────────────────────────────────────────────────────────────

export async function fetchVirtualModels(
  accessToken: string,
): Promise<Result<{ data: VirtualModel[]; api_authoring?: boolean }>> {
  return catalogFetch('/virtual-models', accessToken);
}

export interface BedrockSettings {
  region: string;
  assume_role_arn?: string;
  external_id?: string;
}

export interface VertexAISettings {
  project_id?: string;
  location: string;
  anthropic_location?: string;
}

export interface AzureSettings {
  endpoint: string;
  api_version: string;
  anthropic_endpoint?: string;
}

export interface ProviderHeader {
  name: string;
  value: string;
}

export interface ProviderStatusWire {
  name: string;
  type: string;
  display_name?: string;
  resource: string;
  location?: string;
  credential_mode: string;
  assume_role_arn?: string;
  models?: string[];
  /** `pending`: a console provider this replica has not built or discovered yet. */
  status: 'ready' | 'error' | 'disabled' | 'pending';
  error?: string;
  model_count: number;
  last_discovered_at?: string;
  /** `api` for a provider added in the console; anything else is declared in files. */
  source?: 'declared' | 'api';
  preset?: '' | 'anthropic' | 'openai' | 'compatible' | 'bedrock' | 'vertexai' | 'azure';
  /** The settings and extra headers of a console provider, for its form. Never a credential. */
  bedrock?: BedrockSettings;
  vertexai?: VertexAISettings;
  azure?: AzureSettings;
  headers?: ProviderHeader[];
  enabled?: boolean;
  apis?: string[];
  /** Models named as decision models, for an endpoint that does not mark them. */
  decision_models?: string[];
  /** RFC3339. Only for a console provider with a key. */
  credential_updated_at?: string;
  /** Only for a console provider. */
  version?: number;
}

export async function fetchProviders(
  accessToken: string,
): Promise<Result<{ data: ProviderStatusWire[]; api_authoring?: boolean }>> {
  return catalogFetch('/providers', accessToken);
}

export async function fetchProviderModels(
  accessToken: string,
): Promise<Result<{ data: ProviderModel[] }>> {
  return catalogFetch('/provider-models', accessToken);
}

export async function fetchPricing(
  accessToken: string,
): Promise<Result<{ data: PricingEntryWire[] }>> {
  return catalogFetch('/pricing', accessToken);
}
