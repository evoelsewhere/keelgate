// Client-side fetch helpers for the BFF routes of plugins.

import { ApiRoute } from '@keelgate/lib/routing/api-routes';
import type {
  PluginConnectRequest,
  PluginDetail,
  PluginOptionsRequest,
  PluginProgramsRequest,
  PluginSummary,
  SkillFile,
} from '@keelgate/shared/api';
import { getData, type FetchResult } from './skills-api';

export const fetchPlugins = (params?: {
  search?: string;
  source?: string;
}): Promise<FetchResult<PluginSummary[]>> => getData(ApiRoute.skillPlugins.list(params));

export const fetchPlugin = (source: string, name: string): Promise<FetchResult<PluginDetail>> =>
  getData(ApiRoute.skillPlugins.detail(source, name));

export const fetchPluginFile = (
  source: string,
  name: string,
  path: string,
  signal?: AbortSignal,
): Promise<FetchResult<SkillFile>> =>
  getData(ApiRoute.skillPlugins.file(source, name, path), signal);

export const putPluginPrograms = (
  source: string,
  name: string,
  body: PluginProgramsRequest,
): Promise<FetchResult<PluginDetail>> =>
  getData(ApiRoute.skillPlugins.programs(source, name), undefined, { method: 'PUT', body });

/** A refused value answers with `error.fields`, by option key. */
export const putPluginOptions = (
  source: string,
  name: string,
  body: PluginOptionsRequest,
): Promise<FetchResult<PluginDetail>> =>
  getData(ApiRoute.skillPlugins.options(source, name), undefined, { method: 'PUT', body });

export const connectPluginServer = (
  source: string,
  name: string,
  server: string,
  body: PluginConnectRequest,
): Promise<FetchResult<PluginDetail>> =>
  getData(ApiRoute.skillPlugins.server(source, name, server), undefined, { method: 'PUT', body });

export const disconnectPluginServer = (
  source: string,
  name: string,
  server: string,
): Promise<FetchResult<PluginDetail>> =>
  getData(ApiRoute.skillPlugins.server(source, name, server), undefined, { method: 'DELETE' });
