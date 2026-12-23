// Client-side fetch helpers for the BFF routes of skill sources, previews and uploads.

import { ApiRoute } from '@keelgate/lib/routing/api-routes';
import type {
  AcceptSkillDraftRequest,
  AcceptSkillDraftResponse,
  CheckSkillSourceResponse,
  CreateSkillDraftRequest,
  SkillDraft,
  SkillDraftPlugin,
  SkillFile,
  SkillSourceDetail,
  SkillSourceSummary,
  UpdateSkillSourceRequest,
} from '@keelgate/shared/api';
import type { UploadFile } from '../_utils/upload-files';
import { getData, type FetchResult } from './skills-api';

export const fetchSources = (): Promise<FetchResult<SkillSourceSummary[]>> =>
  getData(ApiRoute.skillSources.list());

export const fetchSource = (slug: string): Promise<FetchResult<SkillSourceDetail>> =>
  getData(ApiRoute.skillSources.detail(slug));

export const updateSource = (
  slug: string,
  body: UpdateSkillSourceRequest,
): Promise<FetchResult<SkillSourceDetail>> =>
  getData(ApiRoute.skillSources.detail(slug), undefined, { method: 'PUT', body });

export const deleteSource = (slug: string): Promise<FetchResult<null>> =>
  getData(ApiRoute.skillSources.detail(slug), undefined, { method: 'DELETE' });

export const deleteUploadedSkill = (name: string): Promise<FetchResult<null>> =>
  getData(ApiRoute.skillSources.uploadedSkill(name), undefined, { method: 'DELETE' });

export const deleteUploadedPlugin = (name: string): Promise<FetchResult<null>> =>
  getData(ApiRoute.skillSources.uploadedPlugin(name), undefined, { method: 'DELETE' });

export const checkSource = (slug: string): Promise<FetchResult<CheckSkillSourceResponse>> =>
  getData(ApiRoute.skillSources.check(slug), undefined, { method: 'POST' });

export const createDraft = (body: CreateSkillDraftRequest): Promise<FetchResult<SkillDraft>> =>
  getData(ApiRoute.skillDrafts.create(), undefined, { method: 'POST', body });

export const fetchDraft = (id: string): Promise<FetchResult<SkillDraft>> =>
  getData(ApiRoute.skillDrafts.detail(id));

export const fetchDraftPlugin = (
  id: string,
  name: string,
): Promise<FetchResult<SkillDraftPlugin>> => getData(ApiRoute.skillDrafts.plugin(id, name));

export const fetchDraftFile = (
  id: string,
  plugin: string,
  skill: string,
  file: string,
): Promise<FetchResult<SkillFile>> => getData(ApiRoute.skillDrafts.file(id, plugin, skill, file));

export const acceptDraft = (
  id: string,
  body: AcceptSkillDraftRequest,
): Promise<FetchResult<AcceptSkillDraftResponse>> =>
  getData(ApiRoute.skillDrafts.accept(id), undefined, { method: 'POST', body });

export async function uploadFiles(files: UploadFile[]): Promise<FetchResult<SkillDraft>> {
  // The upload is not behind the proxy, which renews the session. Any other call renews it first.
  const renewed = await getData(ApiRoute.skillSources.list());
  if (renewed.error?.status === 401) return { data: null, error: renewed.error };
  const form = new FormData();
  // The part's file name carries the path in the folder.
  for (const { file, path } of files) form.append('files', file, path);
  return getData(ApiRoute.skillDrafts.upload(), undefined, { method: 'POST', form });
}
