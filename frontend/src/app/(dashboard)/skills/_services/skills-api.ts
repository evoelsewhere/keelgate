// Client-side fetch helpers for the /api/skills BFF routes. Never calls skills-service directly.

import { ApiRoute } from '@keelgate/lib/routing/api-routes';
import { skillUsageParams } from '@keelgate/shared/skill-usage';
import type {
  CreateBundleRequest,
  CreateMarketplaceRequest,
  Integration,
  Marketplace,
  MarketplaceBundleUse,
  SkillBundle,
  SkillFile,
  SkillUsageResponse,
  SkillsPage,
  UpdateBundleRequest,
  UpdateMarketplaceRequest,
} from '@keelgate/shared/api';
import {
  invocationOptions,
  skillOutcomes,
  type HistoryQuery,
  type SkillHistoryQuery,
  type SkillUsageWindow,
  type UsageLoader,
  type UsageWindow,
} from '../_types/usage';
import type { BundleRow, SkillsBrowse, SkillsLoadError } from '../_types';

export type FetchResult<T> = { data: T; error: null } | { data: null; error: SkillsLoadError };

/** Never throws; an aborted request returns an error the caller ignores. */
async function getData<T>(
  url: string,
  signal?: AbortSignal,
  init: { method?: 'POST' | 'PATCH' | 'DELETE'; body?: unknown } = {},
): Promise<FetchResult<T>> {
  try {
    const res = await fetch(url, {
      cache: 'no-store',
      signal,
      method: init.method ?? 'GET',
      ...(init.body === undefined
        ? {}
        : { headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(init.body) }),
    });
    // A delete answers 204 with no body.
    if (res.status === 204) return { data: null as T, error: null };
    const body = (await res.json().catch(() => ({}))) as { data?: T; message?: string };
    if (res.ok && body.data) return { data: body.data, error: null };
    return {
      data: null,
      error: { status: res.status, message: body.message ?? `Request failed (${res.status})` },
    };
  } catch {
    return { data: null, error: { status: 0, message: 'Could not reach the server. Try again.' } };
  }
}

/** Fetches one page of the overview. */
export function fetchSkills(
  browse: SkillsBrowse,
  signal: AbortSignal,
): Promise<FetchResult<SkillsPage>> {
  return getData(ApiRoute.skills.GET(browse), signal);
}

/** Fetches one supporting file of a skill. */
export function fetchSkillFile(
  file: { marketplace: string; path: string; file: string },
  signal: AbortSignal,
): Promise<FetchResult<SkillFile>> {
  return getData(ApiRoute.skillFile.GET(file), signal);
}

/** The tenant's bundles with their agent counts. */
export function fetchBundles(): Promise<FetchResult<BundleRow[]>> {
  return getData(ApiRoute.skillBundles.GET());
}

export function createBundle(body: CreateBundleRequest): Promise<FetchResult<SkillBundle>> {
  return getData(ApiRoute.skillBundles.POST(), undefined, { method: 'POST', body });
}

export function updateBundle(
  slug: string,
  body: UpdateBundleRequest,
): Promise<FetchResult<SkillBundle>> {
  return getData(ApiRoute.skillBundle.PATCH(slug), undefined, { method: 'PATCH', body });
}

export function deleteBundle(slug: string): Promise<FetchResult<null>> {
  return getData(ApiRoute.skillBundle.DELETE(slug), undefined, { method: 'DELETE' });
}

export function createMarketplace(
  body: CreateMarketplaceRequest,
): Promise<FetchResult<Marketplace>> {
  return getData(ApiRoute.skillMarketplaces.POST(), undefined, { method: 'POST', body });
}

export function updateMarketplace(
  slug: string,
  body: UpdateMarketplaceRequest,
): Promise<FetchResult<Marketplace>> {
  return getData(ApiRoute.skillMarketplace.PATCH(slug), undefined, { method: 'PATCH', body });
}

/** `bundles` is set when the delete was refused because bundles use the Marketplace. */
export type DeleteMarketplaceResult =
  { ok: true } | { ok: false; message: string; bundles?: MarketplaceBundleUse[] };

export async function deleteMarketplace(
  slug: string,
  confirm: boolean,
): Promise<DeleteMarketplaceResult> {
  try {
    const res = await fetch(ApiRoute.skillMarketplace.DELETE(slug, confirm), { method: 'DELETE' });
    if (res.ok) return { ok: true };
    const body = (await res.json().catch(() => ({}))) as {
      message?: string;
      details?: { bundles?: MarketplaceBundleUse[] };
    };
    return {
      ok: false,
      message: body.message ?? `Request failed (${res.status})`,
      bundles: body.details?.bundles,
    };
  } catch {
    return { ok: false, message: 'Could not reach the server. Try again.' };
  }
}

/** The tenant's GitHub integrations a Marketplace can read through: those with a connection. */
export async function fetchGitHubIntegrations(
  signal: AbortSignal,
): Promise<FetchResult<Integration[]>> {
  const result = await getData<{ integrations: Integration[] }>(
    ApiRoute.integrations.list(),
    signal,
  );
  if (result.error) return result;
  return {
    data: result.data.integrations.filter((i) => i.provider === 'github' && i.connection),
    error: null,
  };
}

export function bundleUsage(slug: string): UsageLoader<HistoryQuery, UsageWindow> {
  return async (period, filters, signal) => {
    const params = skillUsageParams({
      bundle: slug,
      period,
      page: String(filters.page),
      sort: filters.sort,
      dir: filters.dir,
      q: filters.query.trim(),
      agent: filters.agents,
      skill: filters.skills,
      calls: invocationOptions
        .filter(({ label }) => filters.invocations.includes(label))
        .map(({ value }) => value),
    });
    const result = await getData<SkillUsageResponse>(ApiRoute.runs.skillUsage(params), signal);
    return result.error ? result.error.status : result.data;
  };
}

export function skillUsage(
  marketplace: string,
  path: string,
): UsageLoader<SkillHistoryQuery, SkillUsageWindow> {
  return async (period, filters, signal) => {
    const params = skillUsageParams({
      marketplace,
      path,
      period,
      page: String(filters.page),
      q: filters.query.trim(),
      agent: filters.agent,
      in_bundle: filters.bundle,
      calls: skillOutcomes.find(({ label }) => label === filters.outcome)?.value,
    });
    const result = await getData<SkillUsageResponse>(ApiRoute.runs.skillUsage(params), signal);
    if (result.error) return result.error.status;
    return {
      ...result.data,
      runs: result.data.runs.map((run) => ({
        ...run,
        name: run.name || path.split('/').pop()!,
        marketplace: run.marketplace || marketplace,
        title: run.title || run.id,
      })),
    };
  };
}
