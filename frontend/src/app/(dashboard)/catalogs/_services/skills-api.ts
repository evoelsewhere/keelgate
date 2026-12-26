// Client-side fetch helpers for the /api/skills BFF routes. Never calls skills-service directly.

import { ApiRoute } from '@keelgate/lib/routing/api-routes';
import { skillUsageParams } from '@keelgate/shared/skill-usage';
import type {
  CreateBundleRequest,
  SkillBundle,
  SkillFile,
  SkillUsageResponse,
  SkillsPage,
  UpdateBundleRequest,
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
import {
  browseQuery,
  type BundleRow,
  type LibraryBrowse,
  type LibraryPage,
  type SkillsLoadError,
  type SkillsQuery,
} from '../_types';

export type FetchResult<T> = { data: T; error: null } | { data: null; error: SkillsLoadError };

/** Never throws; an aborted request returns an error the caller ignores. */
export async function getData<T>(
  url: string,
  signal?: AbortSignal,
  init: { method?: 'POST' | 'PUT' | 'PATCH' | 'DELETE'; body?: unknown; form?: FormData } = {},
): Promise<FetchResult<T>> {
  try {
    const res = await fetch(url, {
      cache: 'no-store',
      signal,
      method: init.method ?? 'GET',
      // The browser names the form's boundary itself.
      ...(init.form && { body: init.form }),
      ...(init.body === undefined
        ? {}
        : { headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(init.body) }),
    });
    // A delete answers 204 with no body.
    if (res.status === 204) return { data: null as T, error: null };
    const body = (await res.json().catch(() => ({}))) as {
      data?: T;
      message?: string;
      details?: { fields?: Record<string, string> };
    };
    if (res.ok && body.data) return { data: body.data, error: null };
    return {
      data: null,
      error: {
        status: res.status,
        message: body.message ?? `Request failed (${res.status})`,
        ...(body.details?.fields && { fields: body.details.fields }),
      },
    };
  } catch {
    return { data: null, error: { status: 0, message: 'Could not reach the server. Try again.' } };
  }
}

/** One page of the skills of every source, for the bundle wizard's picker. */
export function fetchSkills(
  query: SkillsQuery,
  signal: AbortSignal,
): Promise<FetchResult<SkillsPage>> {
  return getData(ApiRoute.skills.GET(query), signal);
}

/** One page of the library. */
export function fetchLibrary(
  browse: LibraryBrowse,
  signal: AbortSignal,
): Promise<FetchResult<LibraryPage>> {
  return getData(ApiRoute.skillLibrary.GET(browseQuery(browse)), signal);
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
