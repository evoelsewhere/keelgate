// Client-side fetch helpers for the /api/platform-settings BFF routes.

import { ApiRoute } from '@keelgate/lib/routing/api-routes';
import type { EnvironmentSizeReport, RunPause, SoftwareCatalog } from '@keelgate/shared/api';
import type {
  PlatformSetting,
  PlatformSettingsView,
  SettingKey,
  StoredFile,
  ThemeFault,
} from '../_types';

export interface Failure {
  ok: false;
  status: number;
  code: string;
  message: string;
  /** The faults of a theme the server refused. */
  errors?: ThemeFault[];
}

export type Result<T> = { ok: true; data: T } | Failure;

const MESSAGES: Record<string, string> = {
  conflict:
    'Someone else changed this setting. The value shown is the current one. Make your change again.',
  managed_by_file: 'This value is set in a configuration file of the install. Change it there.',
  api_authoring_disabled: 'This organization takes its changes from files.',
  payload_too_large: 'The value is too large to save.',
};

/** The server writes its messages as Go errors, in lower case. */
function sentence(message: string): string {
  const text = message.replace(/^invalid value: /, '');
  return text.charAt(0).toUpperCase() + text.slice(1);
}

async function request<T>(url: string, init?: RequestInit): Promise<Result<T>> {
  let res: Response;
  try {
    res = await fetch(url, { cache: 'no-store', ...init });
  } catch {
    return { ok: false, status: 0, code: '', message: 'The server was not reached. Try again.' };
  }
  const payload = (await res.json().catch(() => null)) as {
    data?: T;
    code?: string;
    message?: string;
    errors?: ThemeFault[];
  } | null;
  if (res.ok && payload?.data !== undefined) return { ok: true, data: payload.data };
  const code = payload?.code ?? '';
  return {
    ok: false,
    status: res.status,
    code,
    message:
      MESSAGES[code] ?? sentence(payload?.message || `Request failed (${res.status}). Try again.`),
    ...(payload?.errors && { errors: payload.errors }),
  };
}

const json = (method: string, body: object): RequestInit => ({
  method,
  headers: { 'Content-Type': 'application/json' },
  body: JSON.stringify(body),
});

export const fetchPlatformSettings = () =>
  request<PlatformSettingsView>(ApiRoute.platformSettings.list());

/** What the server can do now, which the automatic sizes follow. */
export const fetchSizeReport = () =>
  request<EnvironmentSizeReport>(ApiRoute.environmentSizes.get());

export const fetchSoftwareCatalog = () =>
  request<SoftwareCatalog>(ApiRoute.environmentSoftware.get());

export const saveSetting = (key: SettingKey, value: unknown, version: number) =>
  request<PlatformSetting>(ApiRoute.platformSettings.setting(key), json('PUT', { value, version }));

export const resetSetting = (key: SettingKey) =>
  request<PlatformSetting>(ApiRoute.platformSettings.setting(key), { method: 'DELETE' });

export const fetchPause = () => request<RunPause>(ApiRoute.runPause.status(true));

export const startPause = (reason: string, minutes: number) =>
  request<RunPause>(ApiRoute.runPause.status(), json('PUT', { reason, minutes }));

export const endPause = () => request<RunPause>(ApiRoute.runPause.status(), { method: 'DELETE' });

/** Sends the bytes themselves: the server looks at them, and not at a name or type. */
export const uploadThemeFile = async (file: Blob) =>
  request<StoredFile>(ApiRoute.platformSettings.themeAssets(), {
    method: 'POST',
    headers: { 'Content-Type': 'application/octet-stream' },
    body: await file.arrayBuffer(),
  });
