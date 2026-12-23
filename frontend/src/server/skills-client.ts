import 'server-only';

import type {
  AcceptSkillDraftRequest,
  AcceptSkillDraftResponse,
  CheckSkillSourceResponse,
  CreateBundleRequest,
  CreateSkillDraftRequest,
  MarketplaceList,
  PluginConnectRequest,
  PluginDetail,
  PluginList,
  PluginOptionsRequest,
  PluginProgramsRequest,
  Skill,
  SkillBundle,
  SkillBundleList,
  SkillDraft,
  SkillDraftPlugin,
  SkillFile,
  SkillSourceDetail,
  SkillSourceList,
  SkillsPage,
  UpdateBundleRequest,
  UpdateSkillSourceRequest,
} from '@keelgate/shared/api';
import { config } from '@keelgate/server/config';
import { ApiError } from './api-error';
import { segment } from '@keelgate/server/path-segment';

const UPSTREAM_TIMEOUT_MS = 10_000;
/** A preview, a check and an accept read whole repositories from GitHub. */
const REPOSITORY_TIMEOUT_MS = 120_000;

async function refusal(response: Response): Promise<ApiError> {
  const err = (await response.json().catch(() => ({}))) as {
    code?: string;
    message?: string;
    details?: Record<string, unknown>;
  };
  return new ApiError(
    response.status,
    err.code ?? 'UNKNOWN',
    err.message ?? response.statusText,
    err.details,
  );
}

/** skills-service takes the tenant from the forwarded session token. */
async function request<T>(
  path: string,
  accessToken: string,
  init: { method?: 'POST' | 'PUT' | 'PATCH' | 'DELETE'; body?: unknown; timeoutMs?: number } = {},
): Promise<T> {
  const response = await fetch(`${config.skillsServiceUrl}${path}`, {
    method: init.method ?? 'GET',
    headers: {
      Accept: 'application/json',
      Authorization: `Bearer ${accessToken}`,
      ...(init.body === undefined ? {} : { 'Content-Type': 'application/json' }),
    },
    body: init.body === undefined ? undefined : JSON.stringify(init.body),
    cache: 'no-store',
    signal: AbortSignal.timeout(init.timeoutMs ?? UPSTREAM_TIMEOUT_MS),
  });

  if (!response.ok) throw await refusal(response);

  // DELETE answers 204 with no body.
  if (response.status === 204) return undefined as T;
  return (await response.json()) as T;
}

/** GET /marketplaces */
export function fetchMarketplaces(accessToken: string): Promise<MarketplaceList> {
  return request<MarketplaceList>('/marketplaces', accessToken);
}

/** What one page of GET /marketplaces/skills asks for. No marketplace and no keys means every Marketplace. */
export interface SkillsQuery {
  marketplace: string;
  keys: string[];
  search: string;
  offset: number;
  limit: number;
}

/** GET /marketplaces/skills: one page of skills in title order. */
export async function fetchSkills(accessToken: string, page: SkillsQuery): Promise<SkillsPage> {
  const query = new URLSearchParams({ offset: String(page.offset), limit: String(page.limit) });
  if (page.marketplace) query.set('marketplace', page.marketplace);
  // One parameter per key: a path may hold a comma.
  page.keys.forEach((key) => query.append('keys', key));
  if (page.search) query.set('search', page.search);
  return request<SkillsPage>(`/marketplaces/skills?${query.toString()}`, accessToken);
}

function skillPath(slug: string, path: string): string {
  return `/marketplaces/${segment(slug)}/skills/${path.split('/').map(segment).join('/')}`;
}

/** GET /marketplaces/{slug}/skills/{path}: SKILL.md and the list of other files. */
export async function fetchSkill(accessToken: string, slug: string, path: string): Promise<Skill> {
  return request<Skill>(skillPath(slug, path), accessToken);
}

/** GET /marketplaces/{slug}/skills/{path}?file=: one supporting file, held to the same segment rules. */
export async function fetchSkillFile(
  accessToken: string,
  slug: string,
  path: string,
  file: string,
): Promise<SkillFile> {
  file.split('/').forEach(segment);
  const query = new URLSearchParams({ file });
  return request<SkillFile>(`${skillPath(slug, path)}?${query.toString()}`, accessToken);
}

/** GET /plugins: the tenant's plugins, in name order. */
export function fetchPlugins(
  accessToken: string,
  { search, source }: { search?: string; source?: string } = {},
): Promise<PluginList> {
  const query = new URLSearchParams();
  if (search) query.set('search', search);
  if (source) query.set('source', source);
  const qs = query.toString();
  return request<PluginList>(`/plugins${qs ? `?${qs}` : ''}`, accessToken);
}

const pluginPath = (source: string, name: string) => `/plugins/${segment(source)}/${segment(name)}`;

/** GET /plugins/{source}/{name} */
export async function fetchPlugin(
  accessToken: string,
  source: string,
  name: string,
): Promise<PluginDetail> {
  return request<PluginDetail>(pluginPath(source, name), accessToken);
}

/** GET /plugins/{source}/{name}/file?path=: one file of a plugin. */
export async function fetchPluginFile(
  accessToken: string,
  source: string,
  name: string,
  path: string,
): Promise<SkillFile> {
  path.split('/').forEach(segment);
  const query = new URLSearchParams({ path });
  return request<SkillFile>(`${pluginPath(source, name)}/file?${query}`, accessToken);
}

/** PUT /plugins/{source}/{name}/programs: needs skills:write. A changed digest answers 409. */
export async function putPluginPrograms(
  accessToken: string,
  source: string,
  name: string,
  body: PluginProgramsRequest,
): Promise<PluginDetail> {
  return request<PluginDetail>(`${pluginPath(source, name)}/programs`, accessToken, {
    method: 'PUT',
    body,
  });
}

/** PUT /plugins/{source}/{name}/options. A refused value answers 400 with `details.fields`. */
export async function putPluginOptions(
  accessToken: string,
  source: string,
  name: string,
  body: PluginOptionsRequest,
): Promise<PluginDetail> {
  return request<PluginDetail>(`${pluginPath(source, name)}/options`, accessToken, {
    method: 'PUT',
    body,
  });
}

/** PUT /plugins/{source}/{name}/servers/{server}. A changed digest answers 409. */
export async function connectPluginServer(
  accessToken: string,
  source: string,
  name: string,
  server: string,
  body: PluginConnectRequest,
): Promise<PluginDetail> {
  const path = `${pluginPath(source, name)}/servers/${segment(server)}`;
  return request<PluginDetail>(path, accessToken, { method: 'PUT', body });
}

/** DELETE /plugins/{source}/{name}/servers/{server}: answers the plugin. */
export async function disconnectPluginServer(
  accessToken: string,
  source: string,
  name: string,
  server: string,
): Promise<PluginDetail> {
  const path = `${pluginPath(source, name)}/servers/${segment(server)}`;
  return request<PluginDetail>(path, accessToken, { method: 'DELETE' });
}

/** GET /bundles: the tenant's skill bundles with their skills. */
export function fetchBundles(accessToken: string): Promise<SkillBundleList> {
  return request<SkillBundleList>('/bundles', accessToken);
}

/** GET /bundles/{slug} */
export async function fetchBundle(accessToken: string, slug: string): Promise<SkillBundle> {
  return request<SkillBundle>(`/bundles/${segment(slug)}`, accessToken);
}

/** POST /bundles: needs skills:bundles:write. */
export function createBundle(accessToken: string, body: CreateBundleRequest): Promise<SkillBundle> {
  return request<SkillBundle>('/bundles', accessToken, { method: 'POST', body });
}

/** PATCH /bundles/{slug}: a bundle declared in git answers 409. */
export async function updateBundle(
  accessToken: string,
  slug: string,
  body: UpdateBundleRequest,
): Promise<SkillBundle> {
  return request<SkillBundle>(`/bundles/${segment(slug)}`, accessToken, { method: 'PATCH', body });
}

/** DELETE /bundles/{slug} */
export async function deleteBundle(accessToken: string, slug: string): Promise<void> {
  return request<void>(`/bundles/${segment(slug)}`, accessToken, { method: 'DELETE' });
}

// ── Sources, previews and uploads ──────────────────────────────────────────

/** GET /skill-sources */
export function fetchSkillSources(accessToken: string): Promise<SkillSourceList> {
  return request<SkillSourceList>('/skill-sources', accessToken);
}

const sourcePath = (slug: string) => `/skill-sources/${segment(slug)}`;
const draftPath = (id: string) => `/skill-drafts/${segment(id)}`;

/** GET /skill-sources/{slug} */
export async function fetchSkillSource(
  accessToken: string,
  slug: string,
): Promise<SkillSourceDetail> {
  return request<SkillSourceDetail>(sourcePath(slug), accessToken);
}

/** PUT /skill-sources/{slug}: a new ref is resolved at GitHub. */
export async function updateSkillSource(
  accessToken: string,
  slug: string,
  body: UpdateSkillSourceRequest,
): Promise<SkillSourceDetail> {
  return request<SkillSourceDetail>(sourcePath(slug), accessToken, {
    method: 'PUT',
    body,
    timeoutMs: REPOSITORY_TIMEOUT_MS,
  });
}

/** DELETE /skill-sources/{slug}: 409 `in_use` while a bundle holds one of its skills. */
export async function deleteSkillSource(accessToken: string, slug: string): Promise<void> {
  return request<void>(sourcePath(slug), accessToken, { method: 'DELETE' });
}

/** DELETE /skill-sources/uploads/skills/{name} */
export async function deleteUploadedSkill(accessToken: string, name: string): Promise<void> {
  return request<void>(`/skill-sources/uploads/skills/${segment(name)}`, accessToken, {
    method: 'DELETE',
  });
}

/** DELETE /skill-sources/uploads/plugins/{name} */
export async function deleteUploadedPlugin(accessToken: string, name: string): Promise<void> {
  return request<void>(`/skill-sources/uploads/plugins/${segment(name)}`, accessToken, {
    method: 'DELETE',
  });
}

/** POST /skill-sources/{slug}/check */
export async function checkSkillSource(
  accessToken: string,
  slug: string,
): Promise<CheckSkillSourceResponse> {
  return request<CheckSkillSourceResponse>(`${sourcePath(slug)}/check`, accessToken, {
    method: 'POST',
    timeoutMs: REPOSITORY_TIMEOUT_MS,
  });
}

/** GET /skill-sources/{slug}/archive/{path}: the skill as a ZIP file, unread. */
export async function fetchSkillArchive(
  accessToken: string,
  slug: string,
  path: string,
): Promise<Response> {
  const folder = path.split('/').map(segment).join('/');
  const response = await fetch(`${config.skillsServiceUrl}${sourcePath(slug)}/archive/${folder}`, {
    headers: { Authorization: `Bearer ${accessToken}` },
    cache: 'no-store',
    signal: AbortSignal.timeout(REPOSITORY_TIMEOUT_MS),
  });
  if (!response.ok) throw await refusal(response);
  return response;
}

/** POST /skill-drafts */
export function createSkillDraft(
  accessToken: string,
  body: CreateSkillDraftRequest,
): Promise<SkillDraft> {
  return request<SkillDraft>('/skill-drafts', accessToken, {
    method: 'POST',
    body,
    timeoutMs: REPOSITORY_TIMEOUT_MS,
  });
}

/** GET /skill-drafts/{id} */
export async function fetchSkillDraft(accessToken: string, id: string): Promise<SkillDraft> {
  return request<SkillDraft>(draftPath(id), accessToken);
}

/** GET /skill-drafts/{id}/plugins/{name}: reads the plugin on first use. */
export async function fetchSkillDraftPlugin(
  accessToken: string,
  id: string,
  name: string,
): Promise<SkillDraftPlugin> {
  return request<SkillDraftPlugin>(`${draftPath(id)}/plugins/${segment(name)}`, accessToken, {
    timeoutMs: REPOSITORY_TIMEOUT_MS,
  });
}

/** GET /skill-drafts/{id}/plugins/{name}/file: one file of a previewed skill. */
export async function fetchSkillDraftFile(
  accessToken: string,
  id: string,
  name: string,
  skill: string,
  file: string,
): Promise<SkillFile> {
  const query = new URLSearchParams({ skill, file });
  return request<SkillFile>(`${draftPath(id)}/plugins/${segment(name)}/file?${query}`, accessToken);
}

/** POST /skill-drafts/{id}/accept */
export async function acceptSkillDraft(
  accessToken: string,
  id: string,
  body: AcceptSkillDraftRequest,
): Promise<AcceptSkillDraftResponse> {
  return request<AcceptSkillDraftResponse>(`${draftPath(id)}/accept`, accessToken, {
    method: 'POST',
    body,
    timeoutMs: REPOSITORY_TIMEOUT_MS,
  });
}

/** POST /skill-uploads: the form goes on as it arrives, without being held in memory. */
export async function uploadSkillFiles(
  accessToken: string,
  contentType: string,
  body: ReadableStream<Uint8Array>,
): Promise<SkillDraft> {
  const response = await fetch(`${config.skillsServiceUrl}/skill-uploads`, {
    method: 'POST',
    headers: {
      Accept: 'application/json',
      Authorization: `Bearer ${accessToken}`,
      'Content-Type': contentType,
    },
    body,
    // fetch refuses a stream body without it.
    duplex: 'half',
    cache: 'no-store',
    signal: AbortSignal.timeout(REPOSITORY_TIMEOUT_MS),
  } as RequestInit & { duplex: 'half' });
  if (!response.ok) throw await refusal(response);
  return (await response.json()) as SkillDraft;
}
